package wallet

import (
	"fmt"
	"strings"
)

// Cents representa valores monetários em centavos. Usar inteiros evita os
// erros de arredondamento de ponto flutuante (0.1 + 0.2 != 0.3).
type Cents int64

// MaxOperation é o limite por operação (R$ 1.000.000,00), que também protege
// contra overflow em somas de saldo.
const MaxOperation Cents = 100_000_000

// String formata no padrão brasileiro: R$ 1.234,56.
func (c Cents) String() string {
	sinal := ""
	v := int64(c)
	if v < 0 {
		sinal = "-"
		v = -v
	}
	reais := fmt.Sprintf("%d", v/100)
	var b strings.Builder
	for i, r := range reais {
		if i > 0 && (len(reais)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%sR$ %s,%02d", sinal, b.String(), v%100)
}

func validateAmount(amount Cents) error {
	if amount <= 0 {
		return ErrInvalidAmount
	}
	if amount > MaxOperation {
		return ErrAmountTooLarge
	}
	return nil
}
