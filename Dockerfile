# Etapa 1: compila um binário estático
FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /wallet ./cmd/api

# Etapa 2: imagem final mínima, sem shell e sem root
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /wallet /wallet
ENV ADDR=:8080 JOURNAL_PATH=/data/wallet.journal
VOLUME ["/data"]
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/wallet"]
