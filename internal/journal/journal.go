// Package journal grava eventos em um arquivo JSON Lines append-only.
// É o mesmo princípio do write-ahead log de bancos de dados: o evento é
// persistido antes de alterar o estado, então um restart reconstrói tudo.
package journal

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/genuinovictor/go-wallet-api/internal/wallet"
)

type File struct {
	mu   sync.Mutex
	f    *os.File
	sync bool
}

// Open abre (ou cria) o journal. Com syncWrites=true cada evento faz fsync,
// garantindo durabilidade mesmo se a máquina desligar.
func Open(path string, syncWrites bool) (*File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &File{f: f, sync: syncWrites}, nil
}

func (j *File) Append(ev wallet.Event) error {
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	j.mu.Lock()
	defer j.mu.Unlock()
	if _, err := j.f.Write(line); err != nil {
		return err
	}
	if j.sync {
		return j.f.Sync()
	}
	return nil
}

// ReadAll lê todos os eventos do início do arquivo.
func (j *File) ReadAll() ([]wallet.Event, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if _, err := j.f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var events []wallet.Event
	sc := bufio.NewScanner(j.f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for n := 1; sc.Scan(); n++ {
		var ev wallet.Event
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			return nil, fmt.Errorf("linha %d corrompida: %w", n, err)
		}
		events = append(events, ev)
	}
	return events, sc.Err()
}

func (j *File) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return errors.Join(j.f.Sync(), j.f.Close())
}
