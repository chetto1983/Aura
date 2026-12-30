// Package decide asks a decision model questions about a state, on llama.cpp's /v1/systemone
// (v1.1.1 tools/server/README.md) or OpenRouter's Decisions API (api-reference/alphadecisions). It knows no
// domain. openai-go's typed Client.Decisions is OpenAI's own shape, so the request goes through client.Post.
package decide

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	openai "github.com/openai/openai-go/v3"
)

// Option is one answer the model may choose, with the text it reads to tell the options apart, if any.
type Option struct{ Name, Description string }

// Question is what the model is asked about a state: a choice among Options, or a yes or no.
type Question struct {
	Instructions string
	Options      []Option // sent in this order
	YesNo        bool
}

// Answer is what the model said to one question.
type Answer struct {
	Probabilities map[string]float64 // of a choice: every option's, by the caller's names
	Yes           float64            // of a yes or no: the probability of yes
}

// Route says where a question goes and how it is paid for.
type Route struct {
	BaseURL string
	Model   string // "" is the local sidecar at BaseURL
	Key     func(context.Context) (string, error)
}

// Off reports a route with no base and no model.
func (r Route) Off() bool { return r.BaseURL == "" && r.Model == "" }

// Hosted reports a route that names a model, which is OpenRouter's.
func (r Route) Hosted() bool { return r.Model != "" }

var (
	// ErrNoRoute is a question put to a route that is off or has no base URL.
	ErrNoRoute = errors.New("decide: no route")
	// ErrNoCredential is a hosted route whose key is missing, empty or unreadable. Nothing was sent.
	ErrNoCredential = errors.New("decide: no credential for the hosted route")
	// ErrMalformed is an answer to act on nothing: a question without its answer, a choice or
	// probability that names no offered option, an offered option without a probability, or a
	// probability outside [0, 1].
	ErrMalformed = errors.New("decide: malformed answer")

	errLoading = errors.New("decide: the local model is loading")
)

// Client sends questions on HTTP, or on http.DefaultClient when it is nil.
type Client struct{ HTTP *http.Client }

// Ask puts every question about state in one request and returns the answers in the order asked,
// all of them or an error. A passed deadline returns an error satisfying context.DeadlineExceeded.
func (c Client) Ask(ctx context.Context, route Route, state string, qs []Question) ([]Answer, error) {
	if route.Off() || route.BaseURL == "" {
		return nil, ErrNoRoute
	}
	apiKey := ""
	if route.Hosted() {
		var err error
		if route.Key != nil {
			apiKey, err = route.Key(ctx)
		}
		if err != nil || apiKey == "" {
			return nil, ErrNoCredential
		}
	}
	request, offered := buildRequest(route, state, qs)
	raw, err := post(ctx, c.HTTP, route, request, apiKey)
	if err != nil {
		if apiErr, ok := errors.AsType[*openai.Error](err); ok && !route.Hosted() && apiErr.StatusCode == http.StatusServiceUnavailable {
			return nil, fmt.Errorf("%w (%w)", errLoading, err)
		}
		return nil, err
	}
	return parseAnswers(raw, offered)
}

// ErrorStatus is the HTTP status the route answered with, 0 when the error carries none. A class
// such as "rejected" covers every 4xx; the number tells a 402 (no credits) from a 429 (rate limit)
// without printing the answer's body.
func ErrorStatus(err error) int {
	if apiErr, ok := errors.AsType[*openai.Error](err); ok {
		return apiErr.StatusCode
	}
	return 0
}

// RequestRefused reports a failure of this one request rather than of the route: a 400, 413 or 422,
// or an answer that cannot be acted on, which the same request gets again. Anything else, an
// unknown status included, is the route's: a 402 on OpenRouter is no credits, a 404 no such model.
func RequestRefused(err error) bool {
	switch ErrorStatus(err) {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return true
	}
	return errors.Is(err, ErrMalformed)
}

// ErrorClass names an error for a person, with no text from the answer:
// "no_credential", "unreachable", "loading" (local 503), "rejected" (4xx), "upstream" (5xx), "malformed", "timeout".
func ErrorClass(err error) string {
	if err == nil {
		return ""
	}
	if apiErr, ok := errors.AsType[*openai.Error](err); ok {
		switch {
		case errors.Is(err, errLoading):
			return "loading"
		case apiErr.StatusCode >= 400 && apiErr.StatusCode < 500:
			return "rejected"
		default:
			return "upstream"
		}
	}
	switch {
	case errors.Is(err, ErrNoCredential):
		return "no_credential"
	case errors.Is(err, ErrMalformed):
		return "malformed"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "unreachable"
	}
}
