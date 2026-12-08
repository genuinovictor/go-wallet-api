package wallet

import "errors"

var (
	ErrAccountNotFound     = errors.New("conta não encontrada")
	ErrInvalidAmount       = errors.New("o valor deve ser maior que zero")
	ErrAmountTooLarge      = errors.New("o valor excede o limite por operação")
	ErrInsufficientFunds   = errors.New("saldo insuficiente")
	ErrSameAccount         = errors.New("origem e destino devem ser contas diferentes")
	ErrInvalidOwner        = errors.New("o nome do titular é obrigatório")
	ErrIdempotencyConflict = errors.New("chave de idempotência já usada com outros dados")
)
