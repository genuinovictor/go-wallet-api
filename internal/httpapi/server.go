// Package httpapi expõe a carteira como API REST usando apenas a biblioteca padrão.
package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/genuinovictor/go-wallet-api/internal/wallet"
)

type Server struct {
	svc *wallet.Service
	log *slog.Logger
}

func New(svc *wallet.Service, log *slog.Logger) http.Handler {
	s := &Server{svc: svc, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("POST /accounts", s.createAccount)
	mux.HandleFunc("GET /accounts/{id}", s.getAccount)
	mux.HandleFunc("GET /accounts/{id}/statement", s.statement)
	mux.HandleFunc("POST /accounts/{id}/deposits", s.deposit)
	mux.HandleFunc("POST /accounts/{id}/withdrawals", s.withdraw)
	mux.HandleFunc("POST /transfers", s.transfer)
	return chain(mux, requestID, requestLogger(log), recoverer(log))
}

type accountResponse struct {
	wallet.Account
	BalanceFormatted string `json:"balance_formatted"`
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Owner string `json:"owner"`
	}
	if !decode(w, r, &body) {
		return
	}
	acc, err := s.svc.CreateAccount(body.Owner)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, accountResponse{acc, acc.Balance.String()})
}

func (s *Server) getAccount(w http.ResponseWriter, r *http.Request) {
	acc, err := s.svc.GetAccount(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, accountResponse{acc, acc.Balance.String()})
}

func (s *Server) statement(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit deve estar entre 1 e 500")
			return
		}
		limit = n
	}
	entries, err := s.svc.Statement(r.PathValue("id"), limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

type amountBody struct {
	Amount wallet.Cents `json:"amount_cents"`
}

func (s *Server) deposit(w http.ResponseWriter, r *http.Request) {
	var body amountBody
	if !decode(w, r, &body) {
		return
	}
	tx, err := s.svc.Deposit(r.PathValue("id"), body.Amount, r.Header.Get("Idempotency-Key"))
	s.respondTx(w, tx, err)
}

func (s *Server) withdraw(w http.ResponseWriter, r *http.Request) {
	var body amountBody
	if !decode(w, r, &body) {
		return
	}
	tx, err := s.svc.Withdraw(r.PathValue("id"), body.Amount, r.Header.Get("Idempotency-Key"))
	s.respondTx(w, tx, err)
}

func (s *Server) transfer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From   string       `json:"from"`
		To     string       `json:"to"`
		Amount wallet.Cents `json:"amount_cents"`
	}
	if !decode(w, r, &body) {
		return
	}
	tx, err := s.svc.Transfer(body.From, body.To, body.Amount, r.Header.Get("Idempotency-Key"))
	s.respondTx(w, tx, err)
}

func (s *Server) respondTx(w http.ResponseWriter, tx wallet.Transaction, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, tx)
}

// fail traduz erros de domínio em respostas HTTP.
func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, wallet.ErrAccountNotFound):
		writeError(w, http.StatusNotFound, "account_not_found", err.Error())
	case errors.Is(err, wallet.ErrInsufficientFunds):
		writeError(w, http.StatusUnprocessableEntity, "insufficient_funds", err.Error())
	case errors.Is(err, wallet.ErrIdempotencyConflict):
		writeError(w, http.StatusConflict, "idempotency_conflict", err.Error())
	case errors.Is(err, wallet.ErrInvalidAmount), errors.Is(err, wallet.ErrAmountTooLarge),
		errors.Is(err, wallet.ErrSameAccount), errors.Is(err, wallet.ErrInvalidOwner):
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
	default:
		s.log.Error("erro interno", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "erro interno")
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "corpo JSON inválido: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}
