// SPDX-License-Identifier: MPL-2.0

package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// The `reason` values of an access refusal (body `{ error, reason, needed? }`).
const (
	ReasonPermissionDenied  = "permission-denied"
	ReasonOwnerRequired     = "owner-required"
	ReasonUserNotFound      = "user-not-found"
	ReasonGroupNotFound     = "group-not-found"
	ReasonNameTaken         = "name-taken"
	ReasonUnknownPermission = "unknown-permission"
)

// APIError is a non-2xx answer of the API.
type APIError struct {
	Method string
	Path   string
	Status int
	// Message is the server's `error` text, or the HTTP status text when the body has none.
	Message string
	// Reason is the server's machine `reason`, empty when the answer has none.
	Reason string
	// Needed names the missing permission of a `permission-denied` refusal.
	Needed string
	// Field names the request body field a `bad-request` refusal is about, empty when the answer names none.
	Field string
	// apiShaped is true when the body was the API's JSON error shape (`{ "error": … }`).
	// An unknown route or a proxy in the way answers another body.
	apiShaped bool
	// gone is true when the answer is the route's own "no such object" 404 (answerRule).
	gone bool
}

func (e *APIError) Error() string {
	out := fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.Status, e.Message)
	if e.Reason != "" {
		out += fmt.Sprintf(" (reason: %s)", e.Reason)
	}
	return out
}

type errorBody struct {
	Error  string `json:"error"`
	Reason string `json:"reason"`
	Needed string `json:"needed"`
	Field  string `json:"field"`
}

// The `reason` codes of the error answers the provider branches on.
const (
	ReasonKeyNotFound           = "key-not-found"
	ReasonSecretNotFound        = "secret-not-found"
	ReasonTaskNotFound          = "task-not-found"
	ReasonDeploymentNotFound    = "deployment-not-found"
	ReasonHookNotFound          = "hook-not-found"
	ReasonScheduleNotFound      = "schedule-not-found"
	ReasonTaskSlugTaken         = "task-slug-taken"
	ReasonSecretExists          = "secret-exists"
	ReasonRateLimited           = "rate-limited"
	ReasonAuthThrottled         = "auth-throttled"
	ReasonIdempotencyInProgress = "idempotency-in-progress"
	ReasonDeploymentRace        = "deployment-race"
	ReasonManagedByTaskYAML     = "managed-by-task-yaml"
)

// answerRule names one exact error answer of a route: this status with a JSON
// error body that carries this reason. Any other answer with the same status
// (an unknown route, a proxy page, a body with no reason) does not match. The
// zero rule matches nothing.
type answerRule struct {
	status int
	reason string
}

// goneAnswer is a route's "no such object" 404. Pure.
func goneAnswer(reason string) answerRule {
	return answerRule{status: http.StatusNotFound, reason: reason}
}

// The "no such object" 404 of each route the provider reads or deletes. Only
// that answer means "gone", so a wrong path never drops an object from the state.
var (
	goneUser       = goneAnswer(ReasonUserNotFound)
	goneGroup      = goneAnswer(ReasonGroupNotFound)
	goneKey        = goneAnswer(ReasonKeyNotFound)
	goneSecret     = goneAnswer(ReasonSecretNotFound)
	goneTask       = goneAnswer(ReasonTaskNotFound)
	goneDeployment = goneAnswer(ReasonDeploymentNotFound)
	goneHook       = goneAnswer(ReasonHookNotFound)
	goneSchedule   = goneAnswer(ReasonScheduleNotFound)
)

// taskSlugTaken is the refusal of a task create on the slug of a live task.
var taskSlugTaken = answerRule{status: http.StatusConflict, reason: ReasonTaskSlugTaken}

// secretExists is the refusal of a create-only secret write on a name that exists.
var secretExists = answerRule{status: http.StatusPreconditionFailed, reason: ReasonSecretExists}

// matches reports whether an error answer is this rule's answer. Pure.
func (g answerRule) matches(e *APIError) bool {
	return g.status != 0 && g.reason != "" && e.Status == g.status && e.apiShaped && e.Reason == g.reason
}

// parseAPIError builds the error of a non-2xx answer from its status and body,
// and marks it gone when it is the route's own 404. A body that is not the JSON
// error shape keeps the HTTP status text. Pure.
func parseAPIError(method, path string, status int, body []byte, gone answerRule) *APIError {
	var parsed errorBody
	shaped := json.Unmarshal(body, &parsed) == nil && parsed.Error != ""
	message := parsed.Error
	if !shaped {
		message = http.StatusText(status)
	}
	out := &APIError{Method: method, Path: path, Status: status, Message: message, Reason: parsed.Reason, Needed: parsed.Needed, Field: parsed.Field, apiShaped: shaped}
	out.gone = gone.matches(out)
	return out
}

// asAPIError returns the APIError in err's chain, or nil.
func asAPIError(err error) *APIError {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr
	}
	return nil
}

// IsGone reports whether err is the route's own "no such object" 404: a
// read removes the object from the state, a delete is done.
func IsGone(err error) bool {
	apiErr := asAPIError(err)
	return apiErr != nil && apiErr.gone
}

// HasReason reports whether err is an API error answer with this refusal reason.
func HasReason(err error, reason string) bool {
	apiErr := asAPIError(err)
	return apiErr != nil && reason != "" && apiErr.apiShaped && apiErr.Reason == reason
}

// IsOwnerRequired reports whether err is the refusal a user key gets on an
// owner-only route.
func IsOwnerRequired(err error) bool {
	return HasReason(err, ReasonOwnerRequired)
}

// IsTaskSlugTaken reports whether err is the refusal of a task create on the
// slug of a live task.
func IsTaskSlugTaken(err error) bool {
	apiErr := asAPIError(err)
	return apiErr != nil && taskSlugTaken.matches(apiErr)
}

// IsSecretExists reports whether err is the refusal of a create-only secret
// write on a name that already exists.
func IsSecretExists(err error) bool {
	apiErr := asAPIError(err)
	return apiErr != nil && secretExists.matches(apiErr)
}

// FieldOf returns the request body field an API error answer names, or "".
func FieldOf(err error) string {
	apiErr := asAPIError(err)
	if apiErr == nil || !apiErr.apiShaped {
		return ""
	}
	return apiErr.Field
}
