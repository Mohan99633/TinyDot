package server

import (
	"errors"
	"net/http"
	"net/url"
	"os"

	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func unloadHandler(runtime core.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query, err := url.ParseQuery(r.URL.RawQuery)
		ids := query["model"]
		if err != nil || (len(query) > 0 && (len(query) != 1 || len(ids) != 1 || !manifest.ValidID(ids[0]))) {
			failure(w, http.StatusBadRequest, "expected a single valid model ID or no query")
			return
		}
		unloaded, err := runtime.UnloadText(r.Context(), query.Get("model"))
		switch {
		case errors.Is(err, os.ErrNotExist):
			failure(w, http.StatusNotFound, "model is not installed; import or pull it first")
		case errors.Is(err, core.ErrTextActive):
			failure(w, http.StatusConflict, err.Error())
		case err != nil:
			failure(w, http.StatusInternalServerError, "could not unload the resident model")
		default:
			writeJSON(w, http.StatusOK, map[string]bool{"unloaded": unloaded})
		}
	}
}
