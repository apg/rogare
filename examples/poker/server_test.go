package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestServerErrorPaths covers HTTP-level error handling that contracts
// don't protect (routing, JSON parsing, status codes).
func TestServerErrorPaths(t *testing.T) {
	srv := NewServer()
	mux := srv.Routes()

	t.Run("create/invalid json", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games", "not json"), http.StatusBadRequest)
	})
	t.Run("create/zero opponents", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games", `{"opponents":0}`), http.StatusBadRequest)
	})
	t.Run("create/too many opponents", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games", `{"opponents":5}`), http.StatusBadRequest)
	})
	t.Run("get/not found", func(t *testing.T) {
		assertCode(t, doReq(mux, "GET", "/games/nope", ""), http.StatusNotFound)
	})
	t.Run("redeal/not found", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games/nope/redeal", `{"discard":[0]}`), http.StatusNotFound)
	})
	t.Run("score/not found", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games/nope/score", ""), http.StatusNotFound)
	})

	// Create a game for state-dependent tests.
	w := doReq(mux, "POST", "/games", `{"opponents":1}`)
	var g gameView
	json.NewDecoder(w.Body).Decode(&g)

	t.Run("redeal/bad index", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games/"+g.ID+"/redeal", `{"discard":[9]}`), http.StatusBadRequest)
	})
	t.Run("redeal/empty discard", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games/"+g.ID+"/redeal", `{"discard":[]}`), http.StatusBadRequest)
	})

	doReq(mux, "POST", "/games/"+g.ID+"/score", "")

	t.Run("score/already scored", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games/"+g.ID+"/score", ""), http.StatusBadRequest)
	})
	t.Run("redeal/after score", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games/"+g.ID+"/redeal", `{"discard":[0]}`), http.StatusBadRequest)
	})

	// Second game: redeal then try double-redeal.
	w = doReq(mux, "POST", "/games", `{"opponents":1}`)
	var g2 gameView
	json.NewDecoder(w.Body).Decode(&g2)
	doReq(mux, "POST", "/games/"+g2.ID+"/redeal", `{"discard":[0]}`)

	t.Run("redeal/no redeals remaining", func(t *testing.T) {
		assertCode(t, doReq(mux, "POST", "/games/"+g2.ID+"/redeal", `{"discard":[0]}`), http.StatusBadRequest)
	})
}

// --- helpers ---

func doReq(mux http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func assertCode(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Errorf("status = %d, want %d; body: %s", w.Code, want, w.Body.String())
	}
}
