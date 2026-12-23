package webauth

import (
	"encoding/json"
	"log/slog"
	"net/http"

	authulamodels "github.com/Authula/authula/models"
	emailpasswordconstants "github.com/Authula/authula/plugins/email-password/constants"
)

const signInPath = basePath + "/email-password/sign-in"

// signInUnavailableHook turns a sign-in that failed for any reason but the credentials into a
// 503. Authula's handler answers 401 with err.Error() for every error, a database failure
// included (plugins/email-password/handlers/sign_in_handler.go, v1.52.0). Whatever is not
// exactly its credential answer is treated as a failure, so an unknown shape never leaks.
func signInUnavailableHook() authulamodels.Hook {
	return authulamodels.Hook{
		Stage: authulamodels.HookOnComplete,
		Matcher: func(reqCtx *authulamodels.RequestContext) bool {
			return reqCtx.Method == http.MethodPost &&
				reqCtx.Path == signInPath &&
				reqCtx.ResponseStatus == http.StatusUnauthorized
		},
		Handler: func(reqCtx *authulamodels.RequestContext) error {
			var refusal struct {
				Message string `json:"message"`
			}
			if err := json.Unmarshal(reqCtx.ResponseBody, &refusal); err == nil &&
				refusal.Message == emailpasswordconstants.ErrInvalidCredentials.Error() {
				return nil
			}
			slog.Warn("webauth: sign-in unavailable", "answer", string(reqCtx.ResponseBody))
			reqCtx.SetJSONResponse(http.StatusServiceUnavailable, map[string]string{"message": "sign-in unavailable"})
			return nil
		},
	}
}
