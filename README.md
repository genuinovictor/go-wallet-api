<div align="center">

# 💸 Go Wallet API

**API de carteira digital em Go puro, sem nenhuma dependência externa: transferências seguras sob concorrência, idempotência e persistência por write-ahead log.**

![Go](https://img.shields.io/badge/Go-1.22-1E4D7B?style=flat-square&logo=go&logoColor=white)
![Dependências](https://img.shields.io/badge/dependências-0-1E4D7B?style=flat-square)
![Cobertura](https://img.shields.io/badge/cobertura-~90%25-1E4D7B?style=flat-square)
![Docker](https://img.shields.io/badge/Docker-distroless-1E4D7B?style=flat-square&logo=docker&logoColor=white)
![CI](https://github.com/genuinovictor/go-wallet-api/actions/workflows/ci.yml/badge.svg)

</div>

---

## O problema

Em um sistema de pagamentos, três falhas custam dinheiro de verdade:

1. **Race condition:** duas transferências simultâneas leem o mesmo saldo e a conta fica negativa.
2. **Cobrança em dobro:** o cliente clica duas vezes, ou a rede cai e o app reenvia a requisição.
3. **Perda de dados:** o servidor reinicia e as últimas transações somem.

Este projeto resolve as três, com testes que provam cada solução.

## Como cada problema foi resolvido

| Problema | Solução | Onde |
|---|---|---|
| Race condition | Um mutex por conta. Em transferências, as duas contas são travadas **sempre em ordem crescente de ID**, o que elimina deadlock. | [`service.go`](internal/wallet/service.go) |
| Cobrança em dobro | Header `Idempotency-Key`. Repetir a mesma chave devolve a mesma transação; requisições simultâneas com a mesma chave esperam a primeira terminar. Reusar a chave com outros dados retorna `409`. | [`service.go`](internal/wallet/service.go) |
| Perda de dados | Journal append-only em JSON Lines com `fsync`. O evento é gravado **antes** de o saldo mudar; no restart, os eventos são reaplicados e o estado volta idêntico. | [`journal.go`](internal/journal/journal.go) |
| Erros de arredondamento | Valores em centavos (`int64`), nunca `float`. Limite de R$ 1 milhão por operação. | [`money.go`](internal/wallet/money.go) |

## Testes que provam

```text
$ go test -race -count=1 -cover ./...
ok   internal/httpapi   coverage: 89.0%
ok   internal/journal   coverage: 80.6%
ok   internal/wallet    coverage: 94.7%
```

- **8.000 transferências aleatórias em 16 goroutines** entre 20 contas: o total de dinheiro no sistema é conservado e nenhum saldo fica negativo.
- **50 requisições simultâneas com a mesma chave de idempotência:** o depósito é aplicado uma única vez.
- **Restart:** o journal é fechado, reaberto e reaplicado; saldos e chaves de idempotência continuam valendo.
- **Falha de disco:** se o journal não consegue gravar, o saldo não é alterado.
- Tudo roda com o **detector de race condition** do Go ativo, local e no CI.

Benchmark em 2 núcleos (sem fsync): cerca de **1,4 µs por transferência**, ou seja, centenas de milhares de transferências por segundo.

## Endpoints

| Método | Rota | Descrição |
|---|---|---|
| `POST` | `/accounts` | Cria uma conta `{"owner": "Maria"}` |
| `GET` | `/accounts/{id}` | Saldo em centavos e formatado (`R$ 1.454,10`) |
| `POST` | `/accounts/{id}/deposits` | Depósito `{"amount_cents": 150000}` |
| `POST` | `/accounts/{id}/withdrawals` | Saque |
| `POST` | `/transfers` | Transferência `{"from", "to", "amount_cents"}` |
| `GET` | `/accounts/{id}/statement?limit=50` | Extrato com saldo após cada lançamento |
| `GET` | `/health` | Health check |

Erros seguem um formato único:

```json
{ "error": { "code": "insufficient_funds", "message": "saldo insuficiente" } }
```

| Código HTTP | Quando |
|---|---|
| `400` | JSON inválido, valor fora do limite, mesma conta na origem e no destino |
| `404` | Conta não encontrada |
| `409` | Chave de idempotência reutilizada com dados diferentes |
| `422` | Saldo insuficiente |

Exemplos prontos em [`docs/requests.http`](docs/requests.http).

## Como rodar

```bash
git clone https://github.com/genuinovictor/go-wallet-api.git
cd go-wallet-api

go run ./cmd/api          # sobe em http://localhost:8080
make race                 # testes com detector de race condition
make bench                # benchmark de transferências em paralelo
make docker               # imagem distroless, sem root, com volume para o journal
```

```bash
curl -X POST localhost:8080/accounts -d '{"owner":"Maria"}'
curl -X POST localhost:8080/accounts/<id>/deposits -H "Idempotency-Key: dep-1" -d '{"amount_cents":150000}'
```

| Variável | Padrão | Descrição |
|---|---|---|
| `ADDR` | `:8080` | Endereço do servidor |
| `JOURNAL_PATH` | `wallet.journal` | Arquivo de persistência |
| `JOURNAL_FSYNC` | `true` | `fsync` a cada evento (durabilidade máxima) |

## Arquitetura

```
cmd/api/            → main: configuração, restore do journal, graceful shutdown
internal/wallet/    → regras de negócio, concorrência e idempotência (sem HTTP)
internal/journal/   → persistência append-only (write-ahead log)
internal/httpapi/   → rotas, validação, tradução de erros e middlewares
                      (request ID, log estruturado com slog, recover de panic)
```

O domínio não conhece HTTP nem arquivo: o `Service` recebe uma interface `Journal`, então trocar o arquivo por PostgreSQL ou Kafka não muda nenhuma regra de negócio.

## Decisões e limites

- **Por que sem dependências?** Para mostrar o que a biblioteca padrão do Go entrega: roteamento com métodos e parâmetros (Go 1.22), `slog`, `httptest` e o detector de race.
- **Escala:** o estado vive em memória e o journal cresce sem compactação. Para produção, o próximo passo é snapshot periódico ou trocar o journal por um banco com `SELECT ... FOR UPDATE`.
- **Não implementado de propósito:** autenticação, múltiplas moedas e estorno. Estão no roadmap abaixo.

## Roadmap

- [ ] Implementação do `Journal` com PostgreSQL
- [ ] Snapshot periódico para acelerar o restart
- [ ] Autenticação com JWT
- [ ] Estorno de transações

---

<div align="center">
Feito por <a href="https://www.linkedin.com/in/joaovictorgenuino/">João Victor Genuino</a> · Licença MIT
</div>
