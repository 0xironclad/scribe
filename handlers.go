package main

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/0xironclad/scribe/internal/store"
)

const (
	maxTitleChars       = 200
	maxBodyBytes        = 51200
	maxRequestBodyBytes = 1 << 20
	defaultLimit        = 20
	maxLimit            = 100
)

type Server struct {
	notes  store.NoteRepository
	logger *slog.Logger
}

func newServer(notes store.NoteRepository, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Server{notes: notes, logger: logger}
}

func (s *Server) routes(auth func(http.Handler) http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthHandler)
	mux.HandleFunc("GET /docs", scalarDocsHandler)
	mux.HandleFunc("GET /openapi.yaml", openAPISpecHandler)
	mux.Handle("POST /notes", auth(http.HandlerFunc(s.createNoteHandler)))
	mux.Handle("GET /notes/{id}", auth(http.HandlerFunc(s.getNoteHandler)))
	mux.Handle("DELETE /notes/{id}", auth(http.HandlerFunc(s.DeleteNoteHandler)))
	mux.Handle("PATCH /notes/{id}", auth(http.HandlerFunc(s.updateNoteHandler)))
	mux.Handle("GET /notes", auth(http.HandlerFunc(s.getNotesHandler)))
	return logging(s.logger, recovery(s.logger, mux))
}

func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) getNotesHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	q := r.URL.Query()
	params := store.ListParams{Limit: defaultLimit}

	if v := q.Get("archived"); v != "" {
		archived, err := strconv.ParseBool(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "archived must be true or false")
			return
		}
		params.Archived = archived
	}

	if v := q.Get("limit"); v != "" {
		limit, err := strconv.Atoi(v)
		if err != nil || limit < 1 || limit > maxLimit {
			writeError(w, http.StatusBadRequest, "validation_error", "limit must be between 1 and 100")
			return
		}
		params.Limit = limit
	}

	if v := q.Get("cursor"); v != "" {
		cursor, err := decodeCursor(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "cursor is not valid")
			return
		}
		params.After = &cursor
	}

	notes, hasMore, err := s.notes.List(r.Context(), userID, params)
	if err != nil {
		s.logger.Error("list notes", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "something went wrong")
		return
	}

	resp := struct {
		Notes      []store.Note `json:"notes"`
		NextCursor string       `json:"next_cursor,omitempty"`
	}{Notes: notes}

	if hasMore {
		last := notes[len(notes)-1]
		resp.NextCursor = encodeCursor(store.Cursor{
			Pinned:    last.Pinned,
			UpdatedAt: last.UpdatedAt,
			ID:        last.ID,
		})
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) createNoteHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req struct {
		Title  string `json:"title"`
		Body   string `json:"body"`
		Pinned bool   `json:"pinned"`
	}
	if err := decodeRequest(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be valid JSON")
		return
	}

	if n := utf8.RuneCountInString(req.Title); n < 1 || n > maxTitleChars {
		writeError(w, http.StatusBadRequest, "validation_error", "title must be 1 to 200 characters")
		return
	}
	if len(req.Body) > maxBodyBytes {
		writeError(w, http.StatusBadRequest, "validation_error", "body must be at most 50 KB")
		return
	}

	note, err := s.notes.Create(r.Context(), store.Note{
		UserID: userID,
		Title:  req.Title,
		Body:   req.Body,
		Pinned: req.Pinned,
	})
	if err != nil {
		s.logger.Error("create note", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "something went wrong")
		return
	}

	writeJSON(w, http.StatusCreated, note)
}

func (s *Server) getNoteHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id, err := parseNoteID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "id must be a positive number")
		return
	}

	note, err := s.notes.Get(r.Context(), userID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "note not found")
		return
	}
	if err != nil {
		s.logger.Error("get note", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "something went wrong")
		return
	}

	writeJSON(w, http.StatusOK, note)
}

func (s *Server) DeleteNoteHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id, err := parseNoteID(r.PathValue("id"))

	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "id must be a positive number")
		return
	}

	if err := s.notes.Delete(r.Context(), userID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "note not found")
			return
		}
		s.logger.Error("delete note", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "something went wrong")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) updateNoteHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id, err := parseNoteID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "id must be a positive number")
		return
	}

	var req struct {
		Title    *string `json:"title"`
		Body     *string `json:"body"`
		Pinned   *bool   `json:"pinned"`
		Archived *bool   `json:"archived"`
	}
	if err := decodeRequest(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be valid JSON")
		return
	}
	if req.Title == nil && req.Body == nil && req.Pinned == nil && req.Archived == nil {
		writeError(w, http.StatusBadRequest, "empty_body", "the fields in the request body must be valid")
		return
	}

	if req.Title != nil {
		if n := utf8.RuneCountInString(*req.Title); n < 1 || n > maxTitleChars {
			writeError(w, http.StatusBadRequest, "validation_error", "title must be 1 to 200 characters")
			return
		}
	}
	if req.Body != nil {
		if len(*req.Body) > maxBodyBytes {
			writeError(w, http.StatusBadRequest, "validation_error", "body must be at most 50 KB")
			return
		}
	}
	note, err := s.notes.Update(r.Context(), userID, id, store.NoteUpdate{
		Title:    req.Title,
		Body:     req.Body,
		Pinned:   req.Pinned,
		Archived: req.Archived,
	})

	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "note not found")
		return
	}

	if err != nil {
		s.logger.Error("update note", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "something went wrong")
		return
	}

	writeJSON(w, http.StatusOK, note)

}

func decodeRequest(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request body must contain exactly one JSON value")
		}
		return err
	}
	return nil
}

func parseNoteID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("id must be a positive number")
	}
	return id, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	js, err := json.Marshal(v)
	if err != nil {
		slog.Error("encode response", "error", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"code":"internal_error","message":"something went wrong"}}`)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(js)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
