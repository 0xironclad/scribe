package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/0xironclad/scribe/internal/store"
)

const (
	ownerID    int64 = 1
	strangerID int64 = 2
)

func stubAuth(userID int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), userIDKey, userID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

type fakeRepo struct {
	notes  map[int64]store.Note
	nextID int64

	panicOnGet bool

	listUser    int64
	listParams  store.ListParams
	listNotes   []store.Note
	listHasMore bool
}

var _ store.NoteRepository = (*fakeRepo)(nil)

func newFakeRepo() *fakeRepo {
	now := time.Now()
	return &fakeRepo{
		notes: map[int64]store.Note{
			1: {ID: 1, UserID: ownerID, Title: "mine", Body: "body", CreatedAt: now, UpdatedAt: now},
			2: {ID: 2, UserID: strangerID, Title: "theirs", Body: "secret", CreatedAt: now, UpdatedAt: now},
		},
		nextID:    3,
		listNotes: []store.Note{},
	}
}

func (f *fakeRepo) Create(ctx context.Context, n store.Note) (store.Note, error) {
	n.ID = f.nextID
	f.nextID++
	n.CreatedAt = time.Now()
	n.UpdatedAt = n.CreatedAt
	f.notes[n.ID] = n
	return n, nil
}

func (f *fakeRepo) Get(ctx context.Context, userID, id int64) (store.Note, error) {
	if f.panicOnGet {
		panic("boom")
	}
	n, ok := f.notes[id]
	if !ok || n.UserID != userID {
		return store.Note{}, store.ErrNotFound
	}
	return n, nil
}

func (f *fakeRepo) Delete(ctx context.Context, userID, id int64) error {
	n, ok := f.notes[id]
	if !ok || n.UserID != userID {
		return store.ErrNotFound
	}
	delete(f.notes, id)
	return nil
}

func (f *fakeRepo) Update(ctx context.Context, userID, id int64, u store.NoteUpdate) (store.Note, error) {
	n, ok := f.notes[id]
	if !ok || n.UserID != userID {
		return store.Note{}, store.ErrNotFound
	}
	if u.Title != nil {
		n.Title = *u.Title
	}
	if u.Body != nil {
		n.Body = *u.Body
	}
	if u.Pinned != nil {
		n.Pinned = *u.Pinned
	}
	if u.Archived != nil {
		n.Archived = *u.Archived
	}
	n.UpdatedAt = time.Now()
	f.notes[id] = n
	return n, nil
}

func (f *fakeRepo) List(ctx context.Context, userID int64, p store.ListParams) ([]store.Note, bool, error) {
	f.listUser = userID
	f.listParams = p
	return f.listNotes, f.listHasMore, nil
}

func newTestServer() (*fakeRepo, http.Handler) {
	repo := newFakeRepo()
	srv := newServer(repo, nil)
	return repo, srv.routes(stubAuth(ownerID))
}

func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("error content type = %q, want application/json", got)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("response is not JSON: %q (%v)", rec.Body.String(), err)
	}
	if len(envelope) != 1 || envelope["error"] == nil {
		t.Fatalf("error envelope keys = %v, want only error", envelope)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(envelope["error"], &fields); err != nil || len(fields) != 2 || fields["code"] == nil || fields["message"] == nil {
		t.Fatalf("error fields = %v, want exactly code and message", fields)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not the error shape: %q (%v)", rec.Body.String(), err)
	}
	if body.Error.Code == "" || body.Error.Message == "" {
		t.Fatalf("error must have code and message: %q", rec.Body.String())
	}
	return body.Error.Code
}

func TestWriteJSONEncodeFailureUsesErrorEnvelope(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, make(chan int))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if got := errorCode(t, rec); got != "internal_error" {
		t.Fatalf("error code = %q, want internal_error", got)
	}
}

func decodeNote(t *testing.T, rec *httptest.ResponseRecorder) store.Note {
	t.Helper()
	var n store.Note
	if err := json.Unmarshal(rec.Body.Bytes(), &n); err != nil {
		t.Fatalf("response is not a note: %q (%v)", rec.Body.String(), err)
	}
	return n
}

func TestHealthz(t *testing.T) {
	_, h := newTestServer()
	rec := do(h, "GET", "/healthz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestCreateNote(t *testing.T) {
	longTitle := strings.Repeat("a", 201)
	hugeBody := strings.Repeat("b", maxBodyBytes+1)

	tests := []struct {
		name     string
		body     string
		wantCode int
		wantErr  string
	}{
		{"valid", `{"title":"Groceries","body":"milk","pinned":true}`, http.StatusCreated, ""},
		{"title only", `{"title":"Just a title"}`, http.StatusCreated, ""},
		{"empty title", `{"title":""}`, http.StatusBadRequest, "validation_error"},
		{"missing title", `{"body":"no title"}`, http.StatusBadRequest, "validation_error"},
		{"title too long", `{"title":"` + longTitle + `"}`, http.StatusBadRequest, "validation_error"},
		{"body too big", `{"title":"t","body":"` + hugeBody + `"}`, http.StatusBadRequest, "validation_error"},
		{"malformed json", `{bad`, http.StatusBadRequest, "invalid_json"},
		{"unknown field", `{"title":"x","unexpected":true}`, http.StatusBadRequest, "invalid_json"},
		{"trailing JSON value", `{"title":"x"} {}`, http.StatusBadRequest, "invalid_json"},
		{"request too large", `{"title":"x","body":"` + strings.Repeat("x", maxRequestBodyBytes) + `"}`, http.StatusBadRequest, "invalid_json"},
		{"empty body", ``, http.StatusBadRequest, "invalid_json"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, h := newTestServer()
			rec := do(h, "POST", "/notes", tc.body)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantErr != "" {
				if got := errorCode(t, rec); got != tc.wantErr {
					t.Fatalf("error code = %q, want %q", got, tc.wantErr)
				}
				if len(repo.notes) != 2 {
					t.Fatalf("a rejected request must not create a note, have %d", len(repo.notes))
				}
				return
			}
			n := decodeNote(t, rec)
			if n.ID != 3 {
				t.Fatalf("id = %d, want 3", n.ID)
			}
			if stored := repo.notes[n.ID]; stored.UserID != ownerID {
				t.Fatalf("note owner = %d, want %d (taken from auth context)", stored.UserID, ownerID)
			}
		})
	}
}

func TestGetNote(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		wantCode int
		wantErr  string
	}{
		{"own note", "/notes/1", http.StatusOK, ""},
		{"another user's note", "/notes/2", http.StatusNotFound, "not_found"},
		{"missing", "/notes/999", http.StatusNotFound, "not_found"},
		{"not a number", "/notes/abc", http.StatusBadRequest, "invalid_id"},
		{"zero id", "/notes/0", http.StatusBadRequest, "invalid_id"},
		{"negative id", "/notes/-1", http.StatusBadRequest, "invalid_id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, h := newTestServer()
			rec := do(h, "GET", tc.path, "")
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantCode)
			}
			if tc.wantErr != "" {
				if got := errorCode(t, rec); got != tc.wantErr {
					t.Fatalf("error code = %q, want %q", got, tc.wantErr)
				}
				return
			}
			if n := decodeNote(t, rec); n.Title != "mine" {
				t.Fatalf("title = %q, want mine", n.Title)
			}
		})
	}
}

func TestDeleteNote(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		wantCode    int
		wantErr     string
		wantDeleted int64
	}{
		{"own note", "/notes/1", http.StatusNoContent, "", 1},
		{"another user's note", "/notes/2", http.StatusNotFound, "not_found", 0},
		{"missing", "/notes/999", http.StatusNotFound, "not_found", 0},
		{"not a number", "/notes/abc", http.StatusBadRequest, "invalid_id", 0},
		{"zero id", "/notes/0", http.StatusBadRequest, "invalid_id", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, h := newTestServer()
			rec := do(h, "DELETE", tc.path, "")
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantCode)
			}
			if tc.wantErr != "" {
				if got := errorCode(t, rec); got != tc.wantErr {
					t.Fatalf("error code = %q, want %q", got, tc.wantErr)
				}
			}
			if tc.wantDeleted == 1 {
				if _, ok := repo.notes[1]; ok {
					t.Fatal("note 1 should be gone")
				}
				if rec.Body.Len() != 0 {
					t.Fatalf("204 must have no body, got %q", rec.Body.String())
				}
			} else if len(repo.notes) != 2 {
				t.Fatalf("nothing should be deleted, have %d notes", len(repo.notes))
			}
		})
	}
}

func TestUpdateNote(t *testing.T) {
	longTitle := strings.Repeat("a", 201)
	hugeBody := strings.Repeat("b", maxBodyBytes+1)

	tests := []struct {
		name     string
		path     string
		body     string
		wantCode int
		wantErr  string
		check    func(t *testing.T, n store.Note)
	}{
		{"pin only keeps title and body", "/notes/1", `{"pinned":true}`, http.StatusOK, "",
			func(t *testing.T, n store.Note) {
				if !n.Pinned || n.Title != "mine" || n.Body != "body" {
					t.Fatalf("unexpected note %+v", n)
				}
			}},
		{"title only", "/notes/1", `{"title":"renamed"}`, http.StatusOK, "",
			func(t *testing.T, n store.Note) {
				if n.Title != "renamed" || n.Body != "body" || n.Pinned {
					t.Fatalf("unexpected note %+v", n)
				}
			}},
		{"archive only", "/notes/1", `{"archived":true}`, http.StatusOK, "",
			func(t *testing.T, n store.Note) {
				if !n.Archived || n.Title != "mine" {
					t.Fatalf("unexpected note %+v", n)
				}
			}},
		{"unpin explicit false", "/notes/1", `{"pinned":false}`, http.StatusOK, "",
			func(t *testing.T, n store.Note) {
				if n.Pinned {
					t.Fatalf("unexpected note %+v", n)
				}
			}},
		{"empty object", "/notes/1", `{}`, http.StatusBadRequest, "empty_body", nil},
		{"empty title", "/notes/1", `{"title":""}`, http.StatusBadRequest, "validation_error", nil},
		{"title too long", "/notes/1", `{"title":"` + longTitle + `"}`, http.StatusBadRequest, "validation_error", nil},
		{"body too big", "/notes/1", `{"body":"` + hugeBody + `"}`, http.StatusBadRequest, "validation_error", nil},
		{"malformed json", "/notes/1", `{bad`, http.StatusBadRequest, "invalid_json", nil},
		{"another user's note", "/notes/2", `{"title":"hijack"}`, http.StatusNotFound, "not_found", nil},
		{"missing", "/notes/999", `{"title":"x"}`, http.StatusNotFound, "not_found", nil},
		{"not a number", "/notes/abc", `{"title":"x"}`, http.StatusBadRequest, "invalid_id", nil},
		{"negative id", "/notes/-1", `{"title":"x"}`, http.StatusBadRequest, "invalid_id", nil},
		{"unknown field", "/notes/1", `{"title":"x","unexpected":true}`, http.StatusBadRequest, "invalid_json", nil},
		{"trailing JSON value", "/notes/1", `{"title":"x"} {}`, http.StatusBadRequest, "invalid_json", nil},
		{"request too large", "/notes/1", `{"body":"` + strings.Repeat("x", maxRequestBodyBytes) + `"}`, http.StatusBadRequest, "invalid_json", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, h := newTestServer()
			rec := do(h, "PATCH", tc.path, tc.body)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantErr != "" {
				if got := errorCode(t, rec); got != tc.wantErr {
					t.Fatalf("error code = %q, want %q", got, tc.wantErr)
				}
				if repo.notes[1].Title != "mine" || repo.notes[2].Title != "theirs" {
					t.Fatal("a rejected update must not change any note")
				}
				return
			}
			tc.check(t, decodeNote(t, rec))
		})
	}
}

func TestListNotesParams(t *testing.T) {
	cursor := store.Cursor{Pinned: true, UpdatedAt: time.Date(2026, 12, 2, 1, 43, 10, 719252000, time.UTC), ID: 42}

	tests := []struct {
		name      string
		query     string
		wantCode  int
		wantErr   string
		wantLimit int
		wantArch  bool
		wantAfter *store.Cursor
	}{
		{"defaults", "", http.StatusOK, "", 20, false, nil},
		{"custom limit", "?limit=5", http.StatusOK, "", 5, false, nil},
		{"max limit", "?limit=100", http.StatusOK, "", 100, false, nil},
		{"archived true", "?archived=true", http.StatusOK, "", 20, true, nil},
		{"archived false", "?archived=false", http.StatusOK, "", 20, false, nil},
		{"cursor arrives intact", "?cursor=" + encodeCursor(cursor), http.StatusOK, "", 20, false, &cursor},
		{"limit zero", "?limit=0", http.StatusBadRequest, "validation_error", 0, false, nil},
		{"limit too big", "?limit=101", http.StatusBadRequest, "validation_error", 0, false, nil},
		{"limit not a number", "?limit=abc", http.StatusBadRequest, "validation_error", 0, false, nil},
		{"archived not a bool", "?archived=maybe", http.StatusBadRequest, "validation_error", 0, false, nil},
		{"garbage cursor", "?cursor=@@@", http.StatusBadRequest, "invalid_cursor", 0, false, nil},
		{"base64 but not json", "?cursor=aGVsbG8", http.StatusBadRequest, "invalid_cursor", 0, false, nil},
		{"json but incomplete", "?cursor=e30", http.StatusBadRequest, "invalid_cursor", 0, false, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, h := newTestServer()
			rec := do(h, "GET", "/notes"+tc.query, "")
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantErr != "" {
				if got := errorCode(t, rec); got != tc.wantErr {
					t.Fatalf("error code = %q, want %q", got, tc.wantErr)
				}
				if repo.listUser != 0 {
					t.Fatal("repository must not be called for invalid input")
				}
				return
			}
			p := repo.listParams
			if repo.listUser != ownerID {
				t.Fatalf("listed for user %d, want %d", repo.listUser, ownerID)
			}
			if p.Limit != tc.wantLimit || p.Archived != tc.wantArch {
				t.Fatalf("params = limit %d archived %v, want limit %d archived %v", p.Limit, p.Archived, tc.wantLimit, tc.wantArch)
			}
			if tc.wantAfter == nil {
				if p.After != nil {
					t.Fatalf("After = %+v, want nil", p.After)
				}
				return
			}
			if p.After == nil || p.After.Pinned != tc.wantAfter.Pinned || p.After.ID != tc.wantAfter.ID || !p.After.UpdatedAt.Equal(tc.wantAfter.UpdatedAt) {
				t.Fatalf("After = %+v, want %+v", p.After, tc.wantAfter)
			}
		})
	}
}

func TestListNotesResponse(t *testing.T) {
	t1 := time.Date(2026, 12, 2, 10, 0, 0, 123456000, time.UTC)
	t2 := t1.Add(-time.Hour)

	type listResponse struct {
		Notes      []store.Note `json:"notes"`
		NextCursor *string      `json:"next_cursor"`
	}

	t.Run("empty result is an empty array not null", func(t *testing.T) {
		_, h := newTestServer()
		rec := do(h, "GET", "/notes", "")
		if !strings.Contains(rec.Body.String(), `"notes":[]`) {
			t.Fatalf("body = %q, want notes to be []", rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "next_cursor") {
			t.Fatalf("empty last page must not have next_cursor: %q", rec.Body.String())
		}
	})

	t.Run("last page has no next_cursor", func(t *testing.T) {
		repo, h := newTestServer()
		repo.listNotes = []store.Note{{ID: 10, Title: "a", UpdatedAt: t1}}
		repo.listHasMore = false
		rec := do(h, "GET", "/notes", "")
		var resp listResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if len(resp.Notes) != 1 || resp.NextCursor != nil {
			t.Fatalf("got %d notes, next_cursor %v; want 1 note and no cursor", len(resp.Notes), resp.NextCursor)
		}
	})

	t.Run("more pages gives a cursor built from the last returned note", func(t *testing.T) {
		repo, h := newTestServer()
		repo.listNotes = []store.Note{
			{ID: 10, Title: "a", Pinned: true, UpdatedAt: t1},
			{ID: 9, Title: "b", Pinned: false, UpdatedAt: t2},
		}
		repo.listHasMore = true
		rec := do(h, "GET", "/notes?limit=2", "")
		var resp listResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.NextCursor == nil {
			t.Fatalf("expected next_cursor, body %q", rec.Body.String())
		}
		c, err := decodeCursor(*resp.NextCursor)
		if err != nil {
			t.Fatalf("next_cursor does not decode: %v", err)
		}
		if c.ID != 9 || c.Pinned || !c.UpdatedAt.Equal(t2) {
			t.Fatalf("cursor = %+v, want the last note (id 9, unpinned, %v)", c, t2)
		}
	})
}

func TestProtectedRoutesRequireAuth(t *testing.T) {
	passThrough := func(next http.Handler) http.Handler { return next }
	srv := newServer(newFakeRepo(), nil)
	h := srv.routes(passThrough)

	routes := []struct{ method, path, body string }{
		{"POST", "/notes", `{"title":"x"}`},
		{"GET", "/notes", ""},
		{"GET", "/notes/1", ""},
		{"PATCH", "/notes/1", `{"pinned":true}`},
		{"DELETE", "/notes/1", ""},
	}
	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			rec := do(h, rt.method, rt.path, rt.body)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
			if got := errorCode(t, rec); got != "unauthorized" {
				t.Fatalf("error code = %q, want unauthorized", got)
			}
		})
	}
}

func TestPanicRecovery(t *testing.T) {
	repo, h := newTestServer()
	repo.panicOnGet = true

	rec := do(h, "GET", "/notes/1", "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if got := errorCode(t, rec); got != "internal_error" {
		t.Fatalf("error code = %q, want internal_error", got)
	}

	repo.panicOnGet = false
	if rec := do(h, "GET", "/notes/1", ""); rec.Code != http.StatusOK {
		t.Fatalf("server should keep working after a panic, got %d", rec.Code)
	}
}

func logRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var records []map[string]any
	dec := json.NewDecoder(buf)
	for dec.More() {
		var rec map[string]any
		if err := dec.Decode(&rec); err != nil {
			t.Fatalf("log line is not JSON: %v", err)
		}
		records = append(records, rec)
	}
	return records
}

func TestLoggingMiddleware(t *testing.T) {
	tests := []struct {
		name       string
		handler    http.HandlerFunc
		wantStatus float64
	}{
		{"explicit status", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }, 418},
		{"implicit 200", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }, 200},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			do(logging(newLogger(&buf, "json"), tc.handler), "GET", "/brew", "")

			records := logRecords(t, &buf)
			if len(records) != 1 {
				t.Fatalf("got %d records, want 1: %v", len(records), records)
			}
			rec := records[0]
			if rec["msg"] != "request" || rec["method"] != "GET" || rec["path"] != "/brew" || rec["status"] != tc.wantStatus {
				t.Fatalf("record = %v, want GET /brew %v", rec, tc.wantStatus)
			}
			if _, ok := rec["duration"]; !ok {
				t.Fatalf("record has no duration: %v", rec)
			}
		})
	}

	t.Run("a recovered panic logs the stack and a 500", func(t *testing.T) {
		var buf bytes.Buffer
		logger := newLogger(&buf, "json")
		boom := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") })
		do(logging(logger, recovery(logger, boom)), "GET", "/boom", "")

		records := logRecords(t, &buf)
		if len(records) != 2 {
			t.Fatalf("got %d records, want 2: %v", len(records), records)
		}
		panicRec, reqRec := records[0], records[1]
		stack, _ := panicRec["stack"].(string)
		if panicRec["level"] != "ERROR" || panicRec["panic"] != "boom" || stack == "" {
			t.Fatalf("panic record = %v", panicRec)
		}
		if reqRec["status"] != float64(500) || reqRec["path"] != "/boom" {
			t.Fatalf("request record = %v, want 500 for /boom", reqRec)
		}
	})
}
