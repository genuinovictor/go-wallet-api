package wallet

import (
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"testing"
)

func newAccount(t *testing.T, s *Service, saldo Cents) string {
	t.Helper()
	acc, err := s.CreateAccount("Teste")
	if err != nil {
		t.Fatal(err)
	}
	if saldo > 0 {
		if _, err := s.Deposit(acc.ID, saldo, ""); err != nil {
			t.Fatal(err)
		}
	}
	return acc.ID
}

func balance(t *testing.T, s *Service, id string) Cents {
	t.Helper()
	acc, err := s.GetAccount(id)
	if err != nil {
		t.Fatal(err)
	}
	return acc.Balance
}

func TestOperacoesBasicas(t *testing.T) {
	s := NewService(nil)
	a := newAccount(t, s, 10_000)
	b := newAccount(t, s, 0)

	if _, err := s.Withdraw(a, 2_500, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transfer(a, b, 3_000, ""); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, a); got != 4_500 {
		t.Errorf("saldo A = %v, esperado R$ 45,00", got)
	}
	if got := balance(t, s, b); got != 3_000 {
		t.Errorf("saldo B = %v, esperado R$ 30,00", got)
	}

	extrato, _ := s.Statement(a, 0)
	if len(extrato) != 3 || extrato[0].Amount != -3_000 || extrato[0].BalanceAfter != 4_500 {
		t.Errorf("extrato inesperado: %+v", extrato)
	}
}

func TestErros(t *testing.T) {
	s := NewService(nil)
	a := newAccount(t, s, 1_000)
	b := newAccount(t, s, 0)

	casos := []struct {
		nome string
		op   func() error
		erro error
	}{
		{"saldo insuficiente", func() error { _, err := s.Withdraw(a, 1_001, ""); return err }, ErrInsufficientFunds},
		{"valor zero", func() error { _, err := s.Deposit(a, 0, ""); return err }, ErrInvalidAmount},
		{"valor negativo", func() error { _, err := s.Transfer(a, b, -1, ""); return err }, ErrInvalidAmount},
		{"acima do limite", func() error { _, err := s.Deposit(a, MaxOperation+1, ""); return err }, ErrAmountTooLarge},
		{"mesma conta", func() error { _, err := s.Transfer(a, a, 10, ""); return err }, ErrSameAccount},
		{"conta inexistente", func() error { _, err := s.Transfer(a, "acc_x", 10, ""); return err }, ErrAccountNotFound},
		{"titular vazio", func() error { _, err := s.CreateAccount("  "); return err }, ErrInvalidOwner},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if err := c.op(); !errors.Is(err, c.erro) {
				t.Errorf("erro = %v, esperado %v", err, c.erro)
			}
		})
	}
	if got := balance(t, s, a); got != 1_000 {
		t.Errorf("operações com erro alteraram o saldo: %v", got)
	}
}

func TestIdempotencia(t *testing.T) {
	s := NewService(nil)
	a := newAccount(t, s, 0)

	tx1, err := s.Deposit(a, 500, "pedido-123")
	if err != nil {
		t.Fatal(err)
	}
	tx2, err := s.Deposit(a, 500, "pedido-123")
	if err != nil {
		t.Fatal(err)
	}
	if tx1.ID != tx2.ID {
		t.Error("a repetição deveria devolver a mesma transação")
	}
	if got := balance(t, s, a); got != 500 {
		t.Errorf("depósito aplicado duas vezes: %v", got)
	}
	if _, err := s.Deposit(a, 999, "pedido-123"); !errors.Is(err, ErrIdempotencyConflict) {
		t.Errorf("esperado conflito, veio %v", err)
	}
}

func TestIdempotenciaNaoMemorizaFalha(t *testing.T) {
	s := NewService(nil)
	a := newAccount(t, s, 0)
	if _, err := s.Withdraw(a, 100, "saque-1"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatal(err)
	}
	if _, err := s.Deposit(a, 100, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Withdraw(a, 100, "saque-1"); err != nil {
		t.Errorf("nova tentativa com a mesma chave deveria funcionar: %v", err)
	}
}

// Várias goroutines repetindo a mesma requisição ao mesmo tempo
// (o cenário clássico de duplo clique ou retry de rede).
func TestIdempotenciaConcorrente(t *testing.T) {
	s := NewService(nil)
	a := newAccount(t, s, 0)
	var wg sync.WaitGroup
	ids := make([]string, 50)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tx, err := s.Deposit(a, 1_000, "mesma-chave")
			if err != nil {
				t.Error(err)
			}
			ids[i] = tx.ID
		}(i)
	}
	wg.Wait()
	if got := balance(t, s, a); got != 1_000 {
		t.Fatalf("saldo = %v, esperado um único depósito", got)
	}
	for _, id := range ids {
		if id != ids[0] {
			t.Fatal("todas as respostas deveriam ter a mesma transação")
		}
	}
}

// Milhares de transferências aleatórias em paralelo: o dinheiro total
// precisa ser conservado e nenhum saldo pode ficar negativo.
func TestTransferenciasConcorrentesConservamSaldo(t *testing.T) {
	s := NewService(nil)
	const contas, saldoInicial, workers, porWorker = 20, Cents(100_000), 16, 500
	ids := make([]string, contas)
	for i := range ids {
		ids[i] = newAccount(t, s, saldoInicial)
	}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			r := rand.New(rand.NewSource(seed))
			for i := 0; i < porWorker; i++ {
				from, to := ids[r.Intn(contas)], ids[r.Intn(contas)]
				_, err := s.Transfer(from, to, Cents(r.Intn(50_000)+1), "")
				if err != nil && !errors.Is(err, ErrInsufficientFunds) && !errors.Is(err, ErrSameAccount) {
					t.Error(err)
				}
			}
		}(int64(w))
	}
	wg.Wait()

	if total := s.TotalBalance(); total != contas*saldoInicial {
		t.Fatalf("total = %v, esperado %v", total, contas*saldoInicial)
	}
	for _, id := range ids {
		if b := balance(t, s, id); b < 0 {
			t.Fatalf("saldo negativo em %s: %v", id, b)
		}
	}
}

type memJournal struct {
	mu     sync.Mutex
	events []Event
}

func (m *memJournal) Append(e Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, e)
	return nil
}

func TestRestoreReconstroiEstado(t *testing.T) {
	j := &memJournal{}
	s := NewService(j)
	a := newAccount(t, s, 10_000)
	b := newAccount(t, s, 0)
	if _, err := s.Transfer(a, b, 2_500, "tr-1"); err != nil {
		t.Fatal(err)
	}

	r := NewService(nil)
	if err := r.Restore(j.events); err != nil {
		t.Fatal(err)
	}
	if balance(t, r, a) != 7_500 || balance(t, r, b) != 2_500 {
		t.Error("saldos restaurados diferentes do original")
	}
	// A chave de idempotência continua valendo depois do restart.
	if _, err := r.Transfer(a, b, 2_500, "tr-1"); err != nil || balance(t, r, b) != 2_500 {
		t.Errorf("idempotência perdida após restore: %v", err)
	}
}

type failingJournal struct{}

func (failingJournal) Append(Event) error { return errors.New("disco cheio") }

func TestFalhaNoJournalNaoAlteraSaldo(t *testing.T) {
	s := NewService(nil)
	a := newAccount(t, s, 1_000)
	s.journal = failingJournal{}
	if _, err := s.Withdraw(a, 500, ""); err == nil {
		t.Fatal("esperado erro do journal")
	}
	s.journal = noopJournal{}
	if got := balance(t, s, a); got != 1_000 {
		t.Errorf("saldo alterado sem persistência: %v", got)
	}
}

func TestFormatoMoeda(t *testing.T) {
	casos := map[Cents]string{0: "R$ 0,00", 5: "R$ 0,05", 123456: "R$ 1.234,56", 100000000: "R$ 1.000.000,00", -1050: "-R$ 10,50"}
	for v, esperado := range casos {
		if got := v.String(); got != esperado {
			t.Errorf("%d: %q, esperado %q", v, got, esperado)
		}
	}
}

func BenchmarkTransferParalela(b *testing.B) {
	s := NewService(nil)
	ids := make([]string, 100)
	for i := range ids {
		acc, _ := s.CreateAccount(fmt.Sprintf("c%d", i))
		_, _ = s.Deposit(acc.ID, MaxOperation, "")
		ids[i] = acc.ID
	}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		r := rand.New(rand.NewSource(rand.Int63()))
		for pb.Next() {
			_, _ = s.Transfer(ids[r.Intn(100)], ids[r.Intn(100)], 1, "")
		}
	})
}
