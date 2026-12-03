# rain-saver

Backend em Go do site Rain Saver: localiza um endereço e calcula a captação **mensal** de água de chuva e a geração solar, usando o histórico da **estação INMET mais próxima**. A API é pública: não há contas, e nada sobre quem visita é gravado (endereços e resultados ficam no navegador).

Os dados de chuva e radiação solar (`weather_stations`, `station_monthly_rainfall`, `station_monthly_solar`) são povoados pelo [inmet-rain-ingestor](https://github.com/Davi-OS/inmet-rain-ingestor) — este backend só **lê** dessas tabelas, já compiladas por mês/estação. Veja a seção de setup local para semear dados de teste sem rodar a ingestão.

## Stack

- Go 1.25+, [Gin](https://github.com/gin-gonic/gin)
- Postgres via [pgx/v5](https://github.com/jackc/pgx) (sem ORM)
- Docs da API: OpenAPI (`internal/http/openapi.yaml`), Swagger UI em `/docs`

## Setup local

### 1. Dependências

Todas são públicas, então `go build` e `docker build -t rain-saver .` não precisam de credencial do GitHub.

### 2. Variáveis de ambiente

```bash
cp .env.example .env
# edite .env se necessário
```

O Go não carrega `.env` automaticamente fora do processo — `config.Load()` usa [`godotenv`](https://github.com/joho/godotenv), que lê o arquivo `.env` do diretório de trabalho no boot. Isso é suficiente para `go run`/`go test` locais; em produção prefira variáveis de ambiente reais.

### 3. Banco de dados

```bash
docker compose up -d postgres
```

Sobe um Postgres local na porta `5433`.

Rodar as migrações (usando [golang-migrate](https://github.com/golang-migrate/migrate)):

```bash
go install github.com/golang-migrate/migrate/v4/cmd/migrate@latest
migrate -database "postgres://rainsaver:rainsaver@localhost:5433/rainsaver?sslmode=disable" -path migrations up
```

### 4. Dados de estação/chuva (dev)

Como a ingestão real do INMET ainda não existe, semeie estações e chuva mensal sintéticas pra testar localmente:

```bash
psql "postgres://rainsaver:rainsaver@localhost:5433/rainsaver?sslmode=disable" -f scripts/seed_dev_stations.sql
```

Isso não é uma migration — é só um fixture de desenvolvimento (`scripts/seed_dev_stations.sql`), nunca roda em produção.

### 5. Rodar

```bash
go run ./cmd/api
```

Serve em `http://localhost:8081`. Docs em `/docs`, spec em `/openapi.yaml`, healthcheck em `/healthz`. Para subir tudo em containers (banco, migrations e estações de dev), use [`deploy/local`](deploy/local/README.md).

## CI e release

`.github/workflows/docker-publish.yml` roda os testes em todo push e PR. Em push na `main`, o job `release` espera a aprovação do environment `production` (botão **Review deployments → Approve** na aba Actions) e só então publica a imagem no Docker Hub e atualiza o Container App na Azure. Migrations novas continuam manuais e têm que estar aplicadas antes do Approve (o resumo da execução avisa). Detalhes em `docs/DEPLOY_AZURE.md`, seção 8.

## Testes

```bash
go test ./...
```

Os testes de `internal/repository/postgres` precisam de um Postgres real e fazem `TRUNCATE` de todas as tabelas, então só rodam contra um banco **descartável** indicado em `TEST_DATABASE_URL`, cujo nome termine em `_test`:

```bash
# uma vez: cria o banco de teste no container do passo 3 e aplica as migrations
docker exec rain-saver-postgres psql -U rainsaver -d postgres -c "CREATE DATABASE rainsaver_test"
for f in migrations/*.up.sql; do docker exec -i rain-saver-postgres psql -U rainsaver -d rainsaver_test -v ON_ERROR_STOP=1 -q < "$f"; done

TEST_DATABASE_URL="postgres://rainsaver:rainsaver@localhost:5433/rainsaver_test?sslmode=disable" go test ./...
```

Sem a variável esses testes são pulados (`t.Skip`, visível com `-v`); com um banco cujo nome não termina em `_test` eles falham de propósito, para nunca apagar o banco de dev.

## Rotas

Todas são públicas. Especificação completa em `internal/http/openapi.yaml` (ou `/docs`).

| Método | Rota | Limite por IP |
|---|---|---|
| GET | `/healthz`, `/openapi.yaml`, `/docs` | — |
| GET | `/estacoes` | — |
| POST | `/geocode` | rajada de 5, depois 10/min |
| POST | `/pluvial-economy`, `/solar-economy` | rajada de 20, depois 60/min (balde comum) |

- `POST /geocode` recebe `{logradouro, number, bairro, cep, cidade, estado}` e devolve `{latitude, longitude}` (Nominatim/OpenStreetMap). `422` se não localizar, `503` se o geocodificador estiver fora.
- `POST /pluvial-economy` recebe `{latitude, longitude, area_m2}` e devolve os litros por mês, com `station_code` e `distance_km`. `503` sem estações.
- `POST /solar-economy` recebe `{latitude, longitude, panel_power_w, panel_count}` e, opcionalmente, `tariff_brl_per_kwh` (com ele vem a economia em R$). Usa a estação mais próxima **com um ano completo de dado solar** (`kWh = kWp × kWh/m²/dia × dias × 0,85`, plano horizontal). `503` se nenhuma tiver.

Acima do limite a resposta é `429`. O IP é o último item de `X-Forwarded-For` (o que o ingress acrescenta) ou, sem proxy, o da conexão. O estado fica em memória, o que basta para uma réplica.

As tabelas `enderecos`, `pluvial_economy*` e `solar_economy*` não são mais usadas. As migrations continuam criando-as.
