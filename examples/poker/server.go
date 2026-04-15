package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sync"
)

// Server holds in-memory game state.
type Server struct {
	mu    sync.Mutex
	games map[string]*Game
}

func NewServer() *Server {
	return &Server{
		games: make(map[string]*Game),
	}
}

func (s *Server) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /games", s.handleNewGame)
	mux.HandleFunc("GET /games/{id}", s.handleGetGame)
	mux.HandleFunc("POST /games/{id}/redeal", s.handleRedeal)
	mux.HandleFunc("POST /games/{id}/score", s.handleScore)
	return mux
}

// POST /games — start a new game.
// Body: {"opponents": 4}
func (s *Server) handleNewGame(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Opponents int `json:"opponents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}

	if req.Opponents < 1 || req.Opponents > MaxOpponents {
		http.Error(w, fmt.Sprintf(`{"error":"opponents must be 1-%d"}`, MaxOpponents), http.StatusBadRequest)
		return
	}

	id := randomID()
	game := NewGame(id, req.Opponents)

	s.mu.Lock()
	s.games[id] = game
	s.mu.Unlock()

	writeJSON(w, http.StatusCreated, newGameView(game))
}

// GET /games/{id} — view current game state.
func (s *Server) handleGetGame(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	s.mu.Lock()
	game, ok := s.games[id]
	s.mu.Unlock()

	if !ok {
		http.Error(w, `{"error":"game not found"}`, http.StatusNotFound)
		return
	}

	writeJSON(w, http.StatusOK, newGameView(game))
}

// POST /games/{id}/redeal — discard and redraw cards.
// Body: {"discard": [0, 2, 4]}  (indices of cards to discard)
func (s *Server) handleRedeal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	s.mu.Lock()
	game, ok := s.games[id]
	s.mu.Unlock()

	if !ok {
		http.Error(w, `{"error":"game not found"}`, http.StatusNotFound)
		return
	}

	var req struct {
		Discard []int `json:"discard"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		return
	}

	if len(req.Discard) == 0 || len(req.Discard) > HandSize {
		http.Error(w, `{"error":"discard 1-5 card indices"}`, http.StatusBadRequest)
		return
	}

	for _, idx := range req.Discard {
		if idx < 0 || idx >= HandSize {
			http.Error(w, `{"error":"card index must be 0-4"}`, http.StatusBadRequest)
			return
		}
	}

	if game.Scored {
		http.Error(w, `{"error":"game already scored"}`, http.StatusBadRequest)
		return
	}

	if game.Redeals <= 0 {
		http.Error(w, `{"error":"no redeals remaining"}`, http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	err := game.Redeal(req.Discard)
	s.mu.Unlock()

	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, err), http.StatusBadRequest)
		return
	}

	writeJSON(w, http.StatusOK, newGameView(game))
}

// POST /games/{id}/score — score the hand against opponents.
func (s *Server) handleScore(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	s.mu.Lock()
	game, ok := s.games[id]
	s.mu.Unlock()

	if !ok {
		http.Error(w, `{"error":"game not found"}`, http.StatusNotFound)
		return
	}

	if game.Scored {
		http.Error(w, `{"error":"game already scored"}`, http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	result := game.Score()
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, scoreView(game, result))
}

// gameView is the public-facing view of a game (hides opponent cards until scored).
type gameView struct {
	ID       string   `json:"id"`
	Hand     []string `json:"hand"`
	Redeals  int      `json:"redeals_remaining"`
	Scored   bool     `json:"scored"`
	Opponents int     `json:"opponents"`
}

func newGameView(g *Game) gameView {
	return gameView{
		ID:        g.ID,
		Hand:      formatCards(g.Player),
		Redeals:   g.Redeals,
		Scored:    g.Scored,
		Opponents: len(g.Opponents),
	}
}

type scoreViewData struct {
	gameView
	Result struct {
		PlayerHand    []string `json:"player_hand"`
		PlayerRank    string   `json:"player_rank"`
		OpponentHands []struct {
			Cards []string `json:"cards"`
			Rank  string   `json:"rank"`
		} `json:"opponent_hands"`
		Won     bool   `json:"won"`
		Summary string `json:"summary"`
	} `json:"result"`
}

func scoreView(g *Game, result *GameResult) scoreViewData {
	sv := scoreViewData{
		gameView: newGameView(g),
	}
	sv.Result.PlayerHand = formatCards(result.PlayerResult.Cards)
	sv.Result.PlayerRank = result.PlayerResult.RankName
	sv.Result.Won = result.Won
	sv.Result.Summary = result.Summary

	for _, opp := range result.OpponentResults {
		sv.Result.OpponentHands = append(sv.Result.OpponentHands, struct {
			Cards []string `json:"cards"`
			Rank  string   `json:"rank"`
		}{
			Cards: formatCards(opp.Cards),
			Rank:  opp.RankName,
		})
	}

	return sv
}

func formatCards(cards []Card) []string {
	strs := make([]string, len(cards))
	for i, c := range cards {
		strs[i] = c.String()
	}
	return strs
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func randomID() string {
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 8)
	for i := range b {
		b[i] = chars[rand.IntN(len(chars))]
	}
	return string(b)
}
