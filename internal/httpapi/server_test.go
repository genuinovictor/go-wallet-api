package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/genuinovictor/go-wallet-api/internal/wallet"
)

type client struct {
	t   *testing.T
	srv *httptest.Server
}

func newClient(t *testing.T) *client {
	h := New(wallet.NewService(nil), slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &client{t: t, srv: srv}
}

func (c *client) do(method, path, body, idemKey string) (int, map[string]any) {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.srv.URL+path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestFluxoCompleto(t *testing.T) {
	c := newClient(t)

	st, a := c.do("POST", "/accounts", `{"owner":"Ana"}`, "")
	if st != http.StatusCreated {
		t.Fatalf("criar conta: %d %v", st, a)
	}
	_, b := c.do("POST", "/accounts", `{"owner":"Bruno"}`, "")
	idA, idB := a["id"].(string), b["id"].(string)

	if st, out := c.do("POST", "/accounts/"+idA+"/deposits", `{"amount_cents":10000}`, "dep-1"); st != http.StatusCreated {
		t.Fatalf("depósito: %d %v", st, out)
	}
	c.do("POST", "/accounts/"+idA+"/deposits", `{"amount_cents":10000}`, "dep-1") // retry idempotente

	body := `{"from":"` + idA + `","to":"` + idB + `","amount_cents":2550}`
	if st, out := c.do("POST", "/transfers", body, ""); st != http.StatusCreated {
		t.Fatalf("transferência: %d %v", st, out)
	}

	_, acc := c.do("GET", "/accounts/"+idA, "", "")
	if acc["balance_cents"].(float64) != 7450 || acc["balance_formatted"] != "R$ 74,50" {
		t.Errorf("saldo inesperado: %v", acc)
	}

	_, ext := c.do("GET", "/accounts/"+idA+"/statement?limit=10", "", "")
	if n := len(ext["entries"].([]any)); n != 2 {
		t.Errorf("extrato com %d lançamentos, esperado 2", n)
	}
}

func TestCodigosDeErro(t *testing.T) {
	c := newClient(t)
	_, a := c.do("POST", "/accounts", `{"owner":"Ana"}`, "")
	id := a["id"].(string)

	casos := []struct {
		nome, method, path, body string
		status                   int
		code                     string
	}{
		{"json inválido", "POST", "/accounts", `{`, 400, "invalid_json"},
		{"campo desconhecido", "POST", "/accounts", `{"nome":"x"}`, 400, "invalid_json"},
		{"conta inexistente", "GET", "/accounts/acc_nao_existe", "", 404, "account_not_found"},
		{"saldo insuficiente", "POST", "/accounts/" + id + "/withdrawals", `{"amount_cents":1}`, 422, "insufficient_funds"},
		{"valor inválido", "POST", "/accounts/" + id + "/deposits", `{"amount_cents":0}`, 400, "validation_error"},
		{"limit inválido", "GET", "/accounts/" + id + "/statement?limit=0", "", 400, "invalid_limit"},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			st, out := c.do(cs.method, cs.path, cs.body, "")
			if st != cs.status {
				t.Fatalf("status %d, esperado %d (%v)", st, cs.status, out)
			}
			if got := out["error"].(map[string]any)["code"]; got != cs.code {
				t.Errorf("code %v, esperado %s", got, cs.code)
			}
		})
	}

	c.do("POST", "/accounts/"+id+"/deposits", `{"amount_cents":100}`, "k1")
	if st, _ := c.do("POST", "/accounts/"+id+"/deposits", `{"amount_cents":200}`, "k1"); st != http.StatusConflict {
		t.Errorf("conflito de idempotência: status %d", st)
	}
}

func TestRequestID(t *testing.T) {
	c := newClient(t)
	resp, err := http.Get(c.srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("X-Request-ID") == "" {
		t.Error("X-Request-ID ausente")
	}
}
