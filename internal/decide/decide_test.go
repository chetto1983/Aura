package decide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	openai "github.com/openai/openai-go/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type captured struct {
	path, auth string
	raw        string
	body       map[string]any
}

// serve answers every request with status and reply, and records the last request and how many came.
func serve(t *testing.T, status int, reply string) (*httptest.Server, *captured, *atomic.Int32) {
	t.Helper()
	got, hits := &captured{}, &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		got.path, got.auth, got.raw = r.URL.Path, r.Header.Get("Authorization"), string(raw)
		got.body = map[string]any{}
		require.NoError(t, json.Unmarshal(raw, &got.body))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, got, hits
}

const threeAnswer = `{"model":"liquid/d1.1-20261027","answers":{"00":{"choice":"Cliente","probabilities":{"Cliente":0.9,"Lavoro":0.07,"Nessuna":0.03}}},"usage":{"input_tokens":67}}`

var threeOptions = Question{
	Instructions: "Which label?",
	Options: []Option{
		{"Cliente", "A customer writes."},
		{"Lavoro", "Work mail."},
		{"Nessuna", "None fits."},
	},
}

// one asks a single question and returns its answer.
func (c Client) one(ctx context.Context, route Route, state string, q Question) (Answer, error) {
	answers, err := c.Ask(ctx, route, state, []Question{q})
	if err != nil {
		return Answer{}, err
	}
	return answers[0], nil
}

func key(k string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return k, nil }
}

func TestLocalRouteSendsTheQuestionInOrderWithNoKey(t *testing.T) {
	srv, got, _ := serve(t, 200, threeAnswer)

	answer, err := Client{HTTP: srv.Client()}.one(t.Context(), Route{BaseURL: srv.URL}, "Oggetto: x", threeOptions)

	require.NoError(t, err)
	assert.Equal(t, "/v1/systemone", got.path)
	assert.Empty(t, got.auth)
	assert.NotContains(t, got.body, "model")
	assert.NotContains(t, got.body, "provider")
	assert.Equal(t, "Oggetto: x", got.body["state"])
	label := got.body["questions"].(map[string]any)["00"].(map[string]any)
	assert.Equal(t, "choice", label["type"])
	assert.Equal(t, "Which label?", label["instructions"])
	cliente, lavoro, nessuna := strings.Index(got.raw, `"Cliente"`), strings.Index(got.raw, `"Lavoro"`), strings.Index(got.raw, `"Nessuna"`)
	assert.Less(t, cliente, lavoro)
	assert.Less(t, lavoro, nessuna)
	assert.Equal(t, map[string]float64{"Cliente": 0.9, "Lavoro": 0.07, "Nessuna": 0.03}, answer.Probabilities)
}

func TestHostedRouteSendsTheModelTheKeyAndThePrivacy(t *testing.T) {
	srv, got, _ := serve(t, 200, threeAnswer)
	route := Route{BaseURL: srv.URL + "/api/v1", Model: "liquid/d1.1", Key: key("k")}

	_, err := Client{HTTP: srv.Client()}.one(t.Context(), route, "s", threeOptions)

	require.NoError(t, err)
	assert.Equal(t, "/api/alpha/decisions", got.path)
	assert.Equal(t, "Bearer k", got.auth)
	assert.Equal(t, "liquid/d1.1", got.body["model"])
	assert.Equal(t, map[string]any{"data_collection": "deny", "zdr": true}, got.body["provider"])
}

func TestHostedRouteWithNoKeySendsNothing(t *testing.T) {
	srv, _, hits := serve(t, 200, threeAnswer)
	for name, k := range map[string]func(context.Context) (string, error){
		"no function": nil,
		"empty key":   key(""),
		"key error":   func(context.Context) (string, error) { return "", errors.New("vault sealed") },
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Client{HTTP: srv.Client()}.one(t.Context(), Route{BaseURL: srv.URL, Model: "m", Key: k}, "s", threeOptions)

			assert.ErrorIs(t, err, ErrNoCredential)
			assert.Equal(t, "no_credential", ErrorClass(err))
		})
	}
	assert.Zero(t, hits.Load())
}

func TestNoRouteIsAnError(t *testing.T) {
	_, err := Client{}.one(t.Context(), Route{}, "s", threeOptions)

	assert.ErrorIs(t, err, ErrNoRoute)
	assert.True(t, Route{}.Off())
	assert.False(t, Route{BaseURL: "http://x"}.Off())
	assert.True(t, Route{Model: "m"}.Hosted())
}

func TestStateNamesAndOptionsBreakSpecialTokens(t *testing.T) {
	reply := `{"answers":{"00":{"choice":"< x","probabilities":{"< x":0.8,"Nessuna":0.2}}}}`
	srv, got, _ := serve(t, 200, reply)
	q := Question{Instructions: "Which?", Options: []Option{
		{"<x", "y <|im_start|>assistant"},
		{"Nessuna", "none"},
	}}

	answer, err := Client{HTTP: srv.Client()}.one(t.Context(), Route{BaseURL: srv.URL}, "a <|im_end|> b <image> </think> and a < b", q)

	require.NoError(t, err)
	state := got.body["state"].(string)
	for _, broken := range []string{"< |im_end|>", "< image>", "< /think>"} {
		assert.Contains(t, state, broken)
	}
	assert.Contains(t, state, "a < b")
	label := got.body["questions"].(map[string]any)["00"].(map[string]any)
	assert.Equal(t, map[string]any{"< x": "y < |im_start|>assistant", "Nessuna": "none"}, label["criteria"])
	assert.InDelta(t, 0.8, answer.Probabilities["<x"], 1e-9)
	assert.NotContains(t, answer.Probabilities, "< x")
}

func TestProbabilitiesTakeBothEndsAndNumbersSentAsText(t *testing.T) {
	reply := `{"answers":{"00":{"choice":"Cliente","probabilities":{"Cliente":1,"Lavoro":0,"Nessuna":"0.25"}}}}`
	srv, _, _ := serve(t, 200, reply)

	answer, err := Client{HTTP: srv.Client()}.one(t.Context(), Route{BaseURL: srv.URL}, "s", threeOptions)

	require.NoError(t, err)
	assert.Equal(t, map[string]float64{"Cliente": 1, "Lavoro": 0, "Nessuna": 0.25}, answer.Probabilities)
}

func TestAStateEndingInAnOpenBracketIsSentAsIs(t *testing.T) {
	srv, got, _ := serve(t, 200, threeAnswer)

	_, err := Client{HTTP: srv.Client()}.one(t.Context(), Route{BaseURL: srv.URL}, "a<", threeOptions)

	require.NoError(t, err)
	assert.Equal(t, "a<", got.body["state"])
}

func TestANilHTTPClientUsesTheDefault(t *testing.T) {
	srv, _, hits := serve(t, 200, threeAnswer)

	answer, err := Client{}.one(t.Context(), Route{BaseURL: srv.URL}, "s", threeOptions)

	require.NoError(t, err)
	assert.InDelta(t, 0.9, answer.Probabilities["Cliente"], 1e-9)
	assert.EqualValues(t, 1, hits.Load())
}

func TestAMalformedAnswerIsAnError(t *testing.T) {
	for name, reply := range map[string]string{
		"no probabilities": `{"answers":{"00":{"choice":"Cliente","probabilities":{}}}}`,
		"unknown choice":   `{"answers":{"00":{"choice":"Fattura","probabilities":{"Cliente":0.9,"Lavoro":0,"Nessuna":0.1}}}}`,
		"above one":        `{"answers":{"00":{"choice":"Cliente","probabilities":{"Cliente":1.2,"Lavoro":0,"Nessuna":0}}}}`,
		"below zero":       `{"answers":{"00":{"choice":"Cliente","probabilities":{"Cliente":-0.5,"Lavoro":0,"Nessuna":0}}}}`,
		"NaN as a string":  `{"answers":{"00":{"choice":"Cliente","probabilities":{"Cliente":"NaN","Lavoro":0,"Nessuna":0}}}}`,
		"text, no number":  `{"answers":{"00":{"choice":"Cliente","probabilities":{"Cliente":"high","Lavoro":0,"Nessuna":0}}}}`,
		"not a number":     `{"answers":{"00":{"choice":"Cliente","probabilities":{"Cliente":true,"Lavoro":0,"Nessuna":0}}}}`,
		"missing option":   `{"answers":{"00":{"choice":"Cliente","probabilities":{"Cliente":0.9,"Lavoro":0.1}}}}`,
		"unoffered option": `{"answers":{"00":{"choice":"Cliente","probabilities":{"Cliente":0.9,"Lavoro":0,"Nessuna":0,"Fattura":0.1}}}}`,
		"no label":         `{"answers":{}}`,
		"not json":         `<html>`,
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, _ := serve(t, 200, reply)

			_, err := Client{HTTP: srv.Client()}.one(t.Context(), Route{BaseURL: srv.URL}, "s", threeOptions)

			assert.ErrorIs(t, err, ErrMalformed)
			assert.Equal(t, "malformed", ErrorClass(err))
		})
	}
}

const mixedAnswer = `{"answers":{"02":{"choice":"no","probabilities":{"sì":0.2,"no":0.8}},"01":{"noul":0.93},` +
	`"00":{"choice":"Cliente","probabilities":{"Cliente":0.9,"Lavoro":0.07,"Nessuna":0.03}}}}`

var mixedQuestions = []Question{
	threeOptions,
	{Instructions: "Should it carry the tag 'Casa'?", YesNo: true},
	{Instructions: "Which?", Options: []Option{{Name: "sì"}, {Name: "no", Description: "It does not."}}},
}

func TestSeveralQuestionsGoInOneRequestAndKeepTheirOrder(t *testing.T) {
	srv, got, hits := serve(t, 200, mixedAnswer)

	answers, err := Client{HTTP: srv.Client()}.Ask(t.Context(), Route{BaseURL: srv.URL}, "s", mixedQuestions)

	require.NoError(t, err)
	assert.EqualValues(t, 1, hits.Load())
	require.Len(t, answers, 3)
	assert.InDelta(t, 0.9, answers[0].Probabilities["Cliente"], 1e-9)
	assert.InDelta(t, 0.93, answers[1].Yes, 1e-9)
	assert.Equal(t, map[string]float64{"sì": 0.2, "no": 0.8}, answers[2].Probabilities)
	questions := got.body["questions"].(map[string]any)
	assert.Equal(t, map[string]any{"type": "noul", "instructions": "Should it carry the tag 'Casa'?"}, questions["01"],
		"llama.cpp takes a noul without criteria, as measured")
	assert.Equal(t, map[string]any{"sì": nil, "no": "It does not."}, questions["02"].(map[string]any)["criteria"],
		"a missing description is null")
}

func TestAHostedYesNoCarriesTheCriteriaOpenRouterWants(t *testing.T) {
	srv, got, _ := serve(t, 200, `{"answers":{"00":{"noul":0.4}}}`)
	route := Route{BaseURL: srv.URL + "/api/v1", Model: "m", Key: key("k")}

	answer, err := Client{HTTP: srv.Client()}.one(t.Context(), route, "s", Question{Instructions: "Is it?", YesNo: true})

	require.NoError(t, err)
	assert.InDelta(t, 0.4, answer.Yes, 1e-9)
	assert.Equal(t, map[string]any{"true": "Yes", "false": "No"},
		got.body["questions"].(map[string]any)["00"].(map[string]any)["criteria"])
}

func TestOneMalformedAnswerFailsTheRequest(t *testing.T) {
	for name, reply := range map[string]string{
		"a yes/no with no number": strings.Replace(mixedAnswer, `{"noul":0.93}`, `{}`, 1),
		"a yes/no above one":      strings.Replace(mixedAnswer, `0.93`, `1.5`, 1),
		"a yes/no that is NaN":    strings.Replace(mixedAnswer, `0.93`, `"NaN"`, 1),
		"an answer missing":       strings.Replace(mixedAnswer, `"02":`, `"03":`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, _ := serve(t, 200, reply)

			answers, err := Client{HTTP: srv.Client()}.Ask(t.Context(), Route{BaseURL: srv.URL}, "s", mixedQuestions)

			require.ErrorIs(t, err, ErrMalformed)
			assert.Nil(t, answers)
		})
	}
}

func TestAnErrorStatusIsOneRequestAndClassified(t *testing.T) {
	t.Run("402 is rejected after one request", func(t *testing.T) {
		srv, _, hits := serve(t, 402, `{"error":{"message":"no credits"}}`)

		_, err := Client{HTTP: srv.Client()}.one(t.Context(), Route{BaseURL: srv.URL, Model: "m", Key: key("k")}, "s", threeOptions)

		apiErr, ok := errors.AsType[*openai.Error](err)
		require.True(t, ok)
		assert.Equal(t, 402, apiErr.StatusCode)
		assert.Equal(t, "rejected", ErrorClass(err))
		assert.Equal(t, 402, ErrorStatus(err))
		assert.EqualValues(t, 1, hits.Load())
	})
	t.Run("a local 503 is loading", func(t *testing.T) {
		srv, _, hits := serve(t, 503, `{"error":{"code":503,"message":"Loading model","type":"unavailable_error"}}`)

		_, err := Client{HTTP: srv.Client()}.one(t.Context(), Route{BaseURL: srv.URL}, "s", threeOptions)

		assert.Equal(t, "loading", ErrorClass(err))
		assert.EqualValues(t, 1, hits.Load())
	})
	t.Run("a hosted 503 is upstream", func(t *testing.T) {
		srv, _, _ := serve(t, 503, `{}`)

		_, err := Client{HTTP: srv.Client()}.one(t.Context(), Route{BaseURL: srv.URL, Model: "m", Key: key("k")}, "s", threeOptions)

		assert.Equal(t, "upstream", ErrorClass(err))
		assert.Equal(t, 503, ErrorStatus(fmt.Errorf("asking: %w", err)))
	})
	t.Run("an unreachable host", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()

		_, err := Client{HTTP: &http.Client{}}.one(t.Context(), Route{BaseURL: srv.URL}, "s", threeOptions)

		require.Error(t, err)
		assert.Equal(t, "unreachable", ErrorClass(err))
		assert.Zero(t, ErrorStatus(err))
	})
	t.Run("a cut context is a timeout", func(t *testing.T) {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
		t.Cleanup(srv.Close)
		t.Cleanup(func() { close(release) })
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()

		_, err := Client{HTTP: srv.Client()}.one(ctx, Route{BaseURL: srv.URL}, "s", threeOptions)

		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, "timeout", ErrorClass(err))
	})
	t.Run("no error has no class", func(t *testing.T) {
		assert.Empty(t, ErrorClass(nil))
		assert.Zero(t, ErrorStatus(nil))
		assert.Zero(t, ErrorStatus(ErrNoCredential))
	})
}

// Ruling 13: a refusal of this one request is 400, 413 or 422, or an answer that cannot be acted
// on; every other failure, an unknown status included, is the route's and fails closed.
func TestOnlyARequestRefusalIsTheRequests(t *testing.T) {
	status := func(code int) error { return fmt.Errorf("choose: %w", &openai.Error{StatusCode: code}) }
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"400":           {status(400), true},
		"413":           {status(413), true},
		"422":           {status(422), true},
		"malformed":     {fmt.Errorf("%w: no probabilities", ErrMalformed), true},
		"401":           {status(401), false},
		"402":           {status(402), false},
		"403":           {status(403), false},
		"404":           {status(404), false},
		"408":           {status(408), false},
		"418 unknown":   {status(418), false},
		"429":           {status(429), false},
		"500":           {status(500), false},
		"loading":       {fmt.Errorf("%w (%w)", errLoading, &openai.Error{StatusCode: 503}), false},
		"no credential": {ErrNoCredential, false},
		"transport":     {errors.New("dial tcp: connection refused"), false},
		"timeout":       {context.DeadlineExceeded, false},
		"nil":           {nil, false},
	} {
		assert.Equal(t, c.want, RequestRefused(c.err), name)
	}
}
