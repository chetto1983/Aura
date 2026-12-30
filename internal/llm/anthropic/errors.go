package anthropic

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
)

const maxRequestIDBytes = 128

// errorStatus classifies an API error by its type rather than its status: an `error`
// event inside a stream arrives with the stream's own 200.
var errorStatus = map[anthropic.ErrorType]int{
	anthropic.ErrorTypeOverloadedError:     529,
	anthropic.ErrorTypeRateLimitError:      http.StatusTooManyRequests,
	anthropic.ErrorTypeAPIError:            http.StatusInternalServerError,
	anthropic.ErrorTypeTimeoutError:        http.StatusInternalServerError,
	anthropic.ErrorTypeAuthenticationError: http.StatusUnauthorized,
	anthropic.ErrorTypePermissionError:     http.StatusForbidden,
	anthropic.ErrorTypeBillingError:        http.StatusPaymentRequired,
	anthropic.ErrorTypeInvalidRequestError: http.StatusBadRequest,
}

// providerError turns what the SDK returned into the *openai_compat.HTTPError the agent
// loop already classifies (429 and 5xx retry, the rest do not), with the house key
// scrubbed from every string, and names Settings when the key itself was refused.
func providerError(err error, key string) error {
	httpErr, ok := errors.AsType[*openai_compat.HTTPError](err)
	if !ok {
		apiErr, isAPI := errors.AsType[*anthropic.Error](err)
		if !isAPI {
			return openai_compat.ScrubError(err, key)
		}
		httpErr = fromAPIError(apiErr)
	}
	result := *httpErr
	result.Body = openai_compat.ScrubBody(result.Body, key)
	result.RequestID = openai_compat.Scrub(result.RequestID, key)
	// An empty account is documented as a 402 billing_error and arrives as a 400 invalid_request_error
	// (lab VM, 2026-12-30): only its sentence tells it from a malformed request.
	if result.StatusCode == http.StatusBadRequest && strings.Contains(result.Body, "credit balance is too low") {
		result.StatusCode = http.StatusPaymentRequired
	}
	switch result.StatusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("anthropic: Claude refused the API key; check ANTHROPIC_API_KEY in Settings: %w", &result)
	case http.StatusForbidden:
		// permission_error names a model or a feature the account cannot use as often as
		// the key, so this says the request was refused and where access is managed.
		return fmt.Errorf("anthropic: Claude refused the request; check the model's access in the Claude Console: %w", &result)
	case http.StatusPaymentRequired:
		return fmt.Errorf("anthropic: the Claude account has no credit; top up the balance in the Claude Console or change ANTHROPIC_API_KEY in Settings: %w", &result)
	}
	return &result
}

// fromAPIError maps the one *anthropic.Error that reaches this client: an `error` event
// inside a 200 stream, since the idle middleware turns every non-2xx response into an
// HTTPError first. A type this SDK does not name is a server failure.
func fromAPIError(apiErr *anthropic.Error) *openai_compat.HTTPError {
	status, known := errorStatus[apiErr.Type()]
	if !known {
		status = http.StatusInternalServerError
	}
	id := strings.Join(strings.Fields(apiErr.RequestID), " ")
	if len(id) > maxRequestIDBytes {
		id = id[:maxRequestIDBytes]
	}
	return &openai_compat.HTTPError{StatusCode: status, Body: apiErr.RawJSON(), RequestID: id}
}
