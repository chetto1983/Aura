package decide

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/openai/openai-go/v3/option"

	"github.com/chetto1983/aura/internal/openaisdk"
)

// questionID names the question asked at position i. The server answers by name, each question on its own.
func questionID(i int) string { return fmt.Sprintf("%02d", i) }

// yesNoCriteria is what OpenRouter wants on a yes or no question; llama.cpp takes one without.
var yesNoCriteria = criteria{{Name: "true", Description: "Yes"}, {Name: "false", Description: "No"}}

// criteria marshals as a JSON object in slice order: the server reads the options in the order they are
// written, and a Go map would shuffle them. An option with no description is sent as null.
type criteria []Option

func (c criteria) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, option := range c {
		if i > 0 {
			out.WriteByte(',')
		}
		name, err := json.Marshal(option.Name)
		if err != nil {
			return nil, err
		}
		description := []byte("null")
		if option.Description != "" {
			if description, err = json.Marshal(option.Description); err != nil {
				return nil, err
			}
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(description)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

type wireQuestion struct {
	Type         string   `json:"type"`
	Instructions string   `json:"instructions"`
	Criteria     criteria `json:"criteria,omitempty"`
}

type wireProvider struct {
	DataCollection string `json:"data_collection"`
	ZDR            bool   `json:"zdr"`
}

type wireRequest struct {
	State     string                  `json:"state"`
	Questions map[string]wireQuestion `json:"questions"`
	Model     string                  `json:"model,omitempty"`
	Provider  *wireProvider           `json:"provider,omitempty"`
}

type wireAnswer struct {
	Choice        string         `json:"choice"`
	Probabilities map[string]any `json:"probabilities"`
	Noul          any            `json:"noul"`
}

// breakTokens puts a space after every "<" that a non-space character follows. llama.cpp tokenises the
// prompt with special parsing on and escapes nothing (probes-2026-11-03.md: 124 of d1's pieces are special
// tokens and every one starts with "<"), so a mail carrying "<|im_end|>" would otherwise end the turn.
func breakTokens(s string) string {
	var out strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		out.WriteRune(r)
		if r == '<' && i+1 < len(runes) && runes[i+1] != ' ' {
			out.WriteByte(' ')
		}
	}
	return out.String()
}

// post sends the question and returns the raw answer. The hosted path is relative to the base URL's
// parent: Client.Execute resolves it with url.Parse, so "../alpha/decisions" on ".../api/v1/" is
// ".../api/alpha/decisions", where OpenRouter serves its alpha Decisions API. The answer lands in a
// []byte because requestconfig decodes any other destination itself and would report a body that is not
// JSON as a transport error instead of a malformed answer.
func post(ctx context.Context, httpClient *http.Client, route Route, body wireRequest, apiKey string) ([]byte, error) {
	path, opts := "v1/systemone", []option.RequestOption(nil)
	if route.Hosted() {
		path, opts = "../alpha/decisions", []option.RequestOption{option.WithAPIKey(apiKey)}
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	var raw []byte
	err := openaisdk.Client(httpClient, route.BaseURL, opts...).Post(ctx, path, body, &raw)
	return raw, err
}

// buildRequest also returns, for each question, the caller's option names by the names sent; nil for
// a yes or no.
func buildRequest(route Route, state string, qs []Question) (wireRequest, []map[string]string) {
	request := wireRequest{State: breakTokens(state), Questions: make(map[string]wireQuestion, len(qs))}
	offered := make([]map[string]string, len(qs))
	for i, q := range qs {
		if q.YesNo {
			question := wireQuestion{Type: "noul", Instructions: q.Instructions}
			if route.Hosted() {
				question.Criteria = yesNoCriteria
			}
			request.Questions[questionID(i)] = question
			continue
		}
		broken := make(criteria, len(q.Options))
		offered[i] = make(map[string]string, len(q.Options))
		for j, option := range q.Options {
			broken[j] = Option{Name: breakTokens(option.Name), Description: breakTokens(option.Description)}
			offered[i][broken[j].Name] = option.Name
		}
		request.Questions[questionID(i)] = wireQuestion{Type: "choice", Instructions: q.Instructions, Criteria: broken}
	}
	if route.Hosted() {
		request.Model = route.Model
		request.Provider = &wireProvider{DataCollection: "deny", ZDR: true}
	}
	return request, offered
}

// parseAnswers maps the server's broken option names back to the caller's and refuses the whole
// answer when a caller could not act on a part of it.
func parseAnswers(raw []byte, offered []map[string]string) ([]Answer, error) {
	var response struct {
		Answers map[string]wireAnswer `json:"answers"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("%w: not a decisions answer", ErrMalformed)
	}
	answers := make([]Answer, len(offered))
	for i, options := range offered {
		var err error
		if answers[i], err = parseAnswer(response.Answers[questionID(i)], options); err != nil {
			return nil, err
		}
	}
	return answers, nil
}

func parseAnswer(given wireAnswer, options map[string]string) (Answer, error) {
	if options == nil {
		yes, valid := probability(given.Noul)
		if !valid {
			return Answer{}, fmt.Errorf("%w: unusable probability", ErrMalformed)
		}
		return Answer{Yes: yes}, nil
	}
	if _, known := options[given.Choice]; !known {
		return Answer{}, fmt.Errorf("%w: the choice names no option", ErrMalformed)
	}
	if len(given.Probabilities) != len(options) {
		return Answer{}, fmt.Errorf("%w: not one probability for each option", ErrMalformed)
	}
	probabilities := make(map[string]float64, len(options))
	for name, value := range given.Probabilities {
		original, known := options[name]
		p, valid := probability(value)
		if !known || !valid {
			return Answer{}, fmt.Errorf("%w: unusable probability", ErrMalformed)
		}
		probabilities[original] = p
	}
	return Answer{Probabilities: probabilities}, nil
}

// probability reads a number, or the string a server may send for NaN, and accepts only [0, 1].
func probability(value any) (float64, bool) {
	p, ok := value.(float64)
	if text, isText := value.(string); isText {
		parsed, err := strconv.ParseFloat(text, 64)
		p, ok = parsed, err == nil
	}
	return p, ok && !math.IsNaN(p) && p >= 0 && p <= 1
}
