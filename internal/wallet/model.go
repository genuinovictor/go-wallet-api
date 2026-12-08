package wallet

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

type TxType string

const (
	TxDeposit    TxType = "deposit"
	TxWithdrawal TxType = "withdrawal"
	TxTransfer   TxType = "transfer"
)

// Account é a visão pública de uma conta.
type Account struct {
	ID        string    `json:"id"`
	Owner     string    `json:"owner"`
	Balance   Cents     `json:"balance_cents"`
	CreatedAt time.Time `json:"created_at"`
}

// Transaction é um lançamento imutável do livro-razão.
type Transaction struct {
	ID             string    `json:"id"`
	Type           TxType    `json:"type"`
	From           string    `json:"from,omitempty"`
	To             string    `json:"to,omitempty"`
	Amount         Cents     `json:"amount_cents"`
	IdempotencyKey string    `json:"idempotency_key,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Entry é uma linha do extrato, do ponto de vista de uma conta.
type Entry struct {
	TransactionID string    `json:"transaction_id"`
	Type          TxType    `json:"type"`
	Amount        Cents     `json:"amount_cents"` // positivo = crédito, negativo = débito
	BalanceAfter  Cents     `json:"balance_after_cents"`
	Counterparty  string    `json:"counterparty,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// Event é o que vai para o journal. Reaplicar todos os eventos em ordem
// reconstrói exatamente o mesmo estado.
type Event struct {
	Kind        string       `json:"kind"` // "account_created" | "transaction"
	Account     *Account     `json:"account,omitempty"`
	Transaction *Transaction `json:"transaction,omitempty"`
}

func newID(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand só falha se o sistema operacional estiver quebrado
	}
	return prefix + "_" + hex.EncodeToString(b)
}
