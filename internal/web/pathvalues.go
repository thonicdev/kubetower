package web

import (
	"net/http"

	"github.com/thonicdev/kubetower/internal/api"
)

// RefusePathValues answers 400, before next runs, a request whose path names
// no object (api.PathValueProblem), read against the routes of routes: the
// extensions' under `/x/`, for every one of them in one place. The API checks
// its own routes against its own router.
func RefusePathValues(routes *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if detail := api.PathValueProblem(routes, r); detail != "" {
			api.WriteProblem(w, http.StatusBadRequest, api.ProblemInvalidRequest, "Not an address of this console", detail)
			return
		}
		next.ServeHTTP(w, r)
	})
}
