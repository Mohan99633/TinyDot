package server

import (
	"errors"
	"net/http"
	"os"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
	"github.com/Mohan99633/TinyDot/internal/pipeline"
)

func registerSavedPipelines(mux *http.ServeMux, runtime core.Runtime) {
	mux.HandleFunc("GET /api/v1/pipelines", func(w http.ResponseWriter, r *http.Request) {
		definitions, err := runtime.Store.ListPipelines(r.Context())
		if err != nil {
			failure(w, 500, "could not list saved pipelines")
			return
		}
		writeJSON(w, 200, definitions)
	})
	mux.HandleFunc("POST /api/v1/pipelines", func(w http.ResponseWriter, r *http.Request) {
		var definition pipeline.Definition
		if !readPipelineJSON(w, r, &definition, "expected one pipeline definition", 4<<10) {
			return
		}
		if err := definition.Validate(); err != nil {
			failure(w, 400, err.Error())
			return
		}
		switch err := runtime.Store.SavePipeline(r.Context(), definition); {
		case errors.Is(err, artifact.ErrPipelineConflict):
			failure(w, 409, err.Error())
		case err != nil:
			failure(w, 500, "could not save pipeline")
		default:
			writeJSON(w, 200, definition)
		}
	})
	mux.HandleFunc("GET /api/v1/pipelines/{id}", func(w http.ResponseWriter, r *http.Request) {
		if definition, ok := savedPipeline(w, r, runtime.Store); ok {
			writeJSON(w, 200, definition)
		}
	})
	mux.HandleFunc("PUT /api/v1/pipelines/{id}", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Expected   pipeline.Definition `json:"expected"`
			Definition pipeline.Definition `json:"definition"`
		}
		if !readPipelineJSON(w, r, &input, "expected original and replacement pipeline definitions", 8<<10) {
			return
		}
		if input.Expected.ID != r.PathValue("id") || input.Definition.ID != r.PathValue("id") {
			failure(w, 400, "both definitions must match the pipeline ID")
			return
		}
		for _, definition := range []pipeline.Definition{input.Expected, input.Definition} {
			if err := definition.Validate(); err != nil {
				failure(w, 400, err.Error())
				return
			}
		}
		switch err := runtime.Store.UpdatePipeline(r.Context(), input.Expected, input.Definition); {
		case errors.Is(err, artifact.ErrPipelineChanged):
			failure(w, 409, err.Error())
		case err != nil:
			failure(w, 500, "could not update pipeline")
		default:
			writeJSON(w, 200, input.Definition)
		}
	})
	mux.HandleFunc("DELETE /api/v1/pipelines/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !manifest.ValidID(id) {
			failure(w, 400, "invalid pipeline ID")
			return
		}
		if err := runtime.Store.DeletePipeline(r.Context(), id); err != nil {
			failure(w, 500, "could not delete pipeline")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/v1/pipelines/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		definition, ok := savedPipeline(w, r, runtime.Store)
		if !ok {
			return
		}
		var input struct {
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
		}
		if !readPipelineJSON(w, r, &input, "expected one pipeline run with query and documents", 64<<10) {
			return
		}
		run, err := runtime.RunSavedRetrieval(r.Context(), definition, input.Query, input.Documents)
		if err != nil {
			status, message := encoderFailure(err, "retrieval")
			failure(w, status, message)
			return
		}
		writeJSON(w, http.StatusOK, run)
	})
}

func savedPipeline(w http.ResponseWriter, r *http.Request, store *artifact.Store) (pipeline.Definition, bool) {
	id := r.PathValue("id")
	if !manifest.ValidID(id) {
		failure(w, 400, "invalid pipeline ID")
		return pipeline.Definition{}, false
	}
	definition, err := store.Pipeline(r.Context(), id)
	switch {
	case errors.Is(err, os.ErrNotExist):
		failure(w, 404, "pipeline is not saved")
	case err != nil:
		failure(w, 500, "could not load pipeline")
	default:
		return definition, true
	}
	return pipeline.Definition{}, false
}
