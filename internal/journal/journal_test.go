package journal

import (
	"path/filepath"
	"testing"

	"github.com/genuinovictor/go-wallet-api/internal/wallet"
)

func TestJournalSobreviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.journal")

	j, err := Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	s := wallet.NewService(j)
	a, _ := s.CreateAccount("Maria")
	b, _ := s.CreateAccount("José")
	if _, err := s.Deposit(a.ID, 50_000, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transfer(a.ID, b.ID, 12_345, "pix-1"); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}

	j2, err := Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer j2.Close()
	events, err := j2.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 {
		t.Fatalf("eventos = %d, esperado 4", len(events))
	}
	r := wallet.NewService(j2)
	if err := r.Restore(events); err != nil {
		t.Fatal(err)
	}
	accA, _ := r.GetAccount(a.ID)
	accB, _ := r.GetAccount(b.ID)
	if accA.Balance != 37_655 || accB.Balance != 12_345 {
		t.Errorf("saldos após restart: A=%v B=%v", accA.Balance, accB.Balance)
	}
}
