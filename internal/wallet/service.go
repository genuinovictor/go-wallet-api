// Package wallet implementa uma carteira digital com livro-razão em memória,
// controle de concorrência por conta, idempotência e journal write-ahead.
package wallet

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Journal persiste eventos antes de eles serem aplicados (write-ahead log).
type Journal interface {
	Append(Event) error
}

type noopJournal struct{}

func (noopJournal) Append(Event) error { return nil }

type account struct {
	mu      sync.Mutex
	data    Account
	entries []Entry
}

// idemCall guarda o resultado de uma operação idempotente. Requisições
// simultâneas com a mesma chave esperam a primeira terminar.
type idemCall struct {
	done        chan struct{}
	fingerprint string
	tx          Transaction
	err         error
}

type Service struct {
	mu       sync.RWMutex // protege o mapa de contas
	accounts map[string]*account

	idemMu sync.Mutex
	idem   map[string]*idemCall

	journal Journal
	now     func() time.Time
}

func NewService(j Journal) *Service {
	if j == nil {
		j = noopJournal{}
	}
	return &Service{
		accounts: make(map[string]*account),
		idem:     make(map[string]*idemCall),
		journal:  j,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// Restore reaplica eventos do journal sem gravá-los de novo.
func (s *Service) Restore(events []Event) error {
	for i, ev := range events {
		switch ev.Kind {
		case "account_created":
			s.accounts[ev.Account.ID] = &account{data: *ev.Account}
		case "transaction":
			if err := s.apply(*ev.Transaction); err != nil {
				return fmt.Errorf("evento %d: %w", i+1, err)
			}
			if key := ev.Transaction.IdempotencyKey; key != "" {
				done := make(chan struct{})
				close(done)
				s.idem[key] = &idemCall{done: done, fingerprint: fingerprint(*ev.Transaction), tx: *ev.Transaction}
			}
		default:
			return fmt.Errorf("evento %d: tipo desconhecido %q", i+1, ev.Kind)
		}
	}
	return nil
}

func (s *Service) CreateAccount(owner string) (Account, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" || len(owner) > 120 {
		return Account{}, ErrInvalidOwner
	}
	acc := Account{ID: newID("acc"), Owner: owner, CreatedAt: s.now()}
	if err := s.journal.Append(Event{Kind: "account_created", Account: &acc}); err != nil {
		return Account{}, fmt.Errorf("journal: %w", err)
	}
	s.mu.Lock()
	s.accounts[acc.ID] = &account{data: acc}
	s.mu.Unlock()
	return acc, nil
}

func (s *Service) GetAccount(id string) (Account, error) {
	a, err := s.get(id)
	if err != nil {
		return Account{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.data, nil
}

// Statement devolve os lançamentos mais recentes primeiro.
func (s *Service) Statement(id string, limit int) ([]Entry, error) {
	a, err := s.get(id)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if limit <= 0 || limit > len(a.entries) {
		limit = len(a.entries)
	}
	out := make([]Entry, 0, limit)
	for i := len(a.entries) - 1; i >= len(a.entries)-limit; i-- {
		out = append(out, a.entries[i])
	}
	return out, nil
}

func (s *Service) Deposit(accountID string, amount Cents, idemKey string) (Transaction, error) {
	return s.execute(Transaction{Type: TxDeposit, To: accountID, Amount: amount, IdempotencyKey: idemKey})
}

func (s *Service) Withdraw(accountID string, amount Cents, idemKey string) (Transaction, error) {
	return s.execute(Transaction{Type: TxWithdrawal, From: accountID, Amount: amount, IdempotencyKey: idemKey})
}

func (s *Service) Transfer(from, to string, amount Cents, idemKey string) (Transaction, error) {
	return s.execute(Transaction{Type: TxTransfer, From: from, To: to, Amount: amount, IdempotencyKey: idemKey})
}

func fingerprint(t Transaction) string {
	return fmt.Sprintf("%s|%s|%s|%d", t.Type, t.From, t.To, t.Amount)
}

// execute trata a idempotência e delega para commit.
func (s *Service) execute(req Transaction) (Transaction, error) {
	if err := validateAmount(req.Amount); err != nil {
		return Transaction{}, err
	}
	if req.IdempotencyKey == "" {
		return s.commit(req)
	}

	fp := fingerprint(req)
	s.idemMu.Lock()
	if call, ok := s.idem[req.IdempotencyKey]; ok {
		s.idemMu.Unlock()
		<-call.done
		if call.fingerprint != fp {
			return Transaction{}, ErrIdempotencyConflict
		}
		return call.tx, call.err
	}
	call := &idemCall{done: make(chan struct{}), fingerprint: fp}
	s.idem[req.IdempotencyKey] = call
	s.idemMu.Unlock()

	call.tx, call.err = s.commit(req)
	if call.err != nil {
		// Falhas não ficam memorizadas: o cliente pode tentar de novo com a mesma chave.
		s.idemMu.Lock()
		delete(s.idem, req.IdempotencyKey)
		s.idemMu.Unlock()
	}
	close(call.done)
	return call.tx, call.err
}

// commit trava as contas envolvidas em ordem crescente de ID (evita deadlock),
// valida, grava no journal e só então altera os saldos.
func (s *Service) commit(req Transaction) (Transaction, error) {
	ids := involved(req)
	if req.Type == TxTransfer && req.From == req.To {
		return Transaction{}, ErrSameAccount
	}
	locked := make(map[string]*account, len(ids))
	for _, id := range ids {
		a, err := s.get(id)
		if err != nil {
			return Transaction{}, err
		}
		locked[id] = a
	}
	for _, id := range ids {
		locked[id].mu.Lock()
	}
	defer func() {
		for _, id := range ids {
			locked[id].mu.Unlock()
		}
	}()

	if req.From != "" && locked[req.From].data.Balance < req.Amount {
		return Transaction{}, ErrInsufficientFunds
	}

	tx := req
	tx.ID = newID("tx")
	tx.CreatedAt = s.now()
	if err := s.journal.Append(Event{Kind: "transaction", Transaction: &tx}); err != nil {
		return Transaction{}, fmt.Errorf("journal: %w", err)
	}
	applyLocked(tx, locked)
	return tx, nil
}

// apply é usado no Restore, quando ainda não há concorrência.
func (s *Service) apply(tx Transaction) error {
	locked := map[string]*account{}
	for _, id := range involved(tx) {
		a, ok := s.accounts[id]
		if !ok {
			return ErrAccountNotFound
		}
		locked[id] = a
	}
	if tx.From != "" && locked[tx.From].data.Balance < tx.Amount {
		return ErrInsufficientFunds
	}
	applyLocked(tx, locked)
	return nil
}

func applyLocked(tx Transaction, accs map[string]*account) {
	if tx.From != "" {
		a := accs[tx.From]
		a.data.Balance -= tx.Amount
		a.entries = append(a.entries, Entry{
			TransactionID: tx.ID, Type: tx.Type, Amount: -tx.Amount,
			BalanceAfter: a.data.Balance, Counterparty: tx.To, CreatedAt: tx.CreatedAt,
		})
	}
	if tx.To != "" {
		a := accs[tx.To]
		a.data.Balance += tx.Amount
		a.entries = append(a.entries, Entry{
			TransactionID: tx.ID, Type: tx.Type, Amount: tx.Amount,
			BalanceAfter: a.data.Balance, Counterparty: tx.From, CreatedAt: tx.CreatedAt,
		})
	}
}

func involved(t Transaction) []string {
	ids := make([]string, 0, 2)
	if t.From != "" {
		ids = append(ids, t.From)
	}
	if t.To != "" && t.To != t.From {
		ids = append(ids, t.To)
	}
	sort.Strings(ids)
	return ids
}

func (s *Service) get(id string) (*account, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.accounts[id]
	if !ok {
		return nil, ErrAccountNotFound
	}
	return a, nil
}

// TotalBalance soma todos os saldos. Útil para verificar que o dinheiro
// nunca é criado nem destruído por transferências.
func (s *Service) TotalBalance() Cents {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var total Cents
	for _, a := range s.accounts {
		a.mu.Lock()
		total += a.data.Balance
		a.mu.Unlock()
	}
	return total
}
