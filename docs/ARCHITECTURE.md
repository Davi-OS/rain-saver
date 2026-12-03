# rain-saver — Documentação Técnica

Backend da solução Rain Saver: geocodifica endereços, calcula a captação pluvial e estima a geração solar com dados das estações do INMET. API pública, sem contas e sem gravar nada sobre quem usa.

## Visão geral

- **Módulo:** `github.com/Davi-OS/rain-saver`, Go `1.25.0`.
- **Camadas:** `cmd/api` (composição) → `internal/http` (Gin) → `internal/service` (regra de negócio) → `internal/repository` (interfaces) ← `internal/repository/postgres` (implementação, pgx/v5, sem ORM).
- Services dependem só das interfaces em `internal/repository/repository.go`, nunca do pacote `postgres` diretamente — inversão de dependência clássica, permitindo testar a camada de service com fakes em memória sem banco.

```
cmd/api/main.go
internal/
  config/config.go
  domain/{pluvial_economy,solar_economy,weather_station}.go
  http/{server,cors,ratelimit,docs,json,geocode_handler,pluvial_handler,solar_handler,station_handler,healthz_handler}.go
  http/openapi.yaml            (embutido no binário via go:embed)
  geocoding/{geocoding,nominatim}.go
  repository/repository.go     (interface + ErrNotFound)
  repository/postgres/{postgres,weather_station_repository}.go
  service/{geocode_service,pluvial_service,solar_service,station_service,errors}.go
migrations/                    (golang-migrate)
scripts/seed_dev_stations.sql  (fixture de dev, NÃO é migration)
```

### Dependências diretas (go.mod)

| Módulo | Propósito |
|---|---|
| `github.com/gin-gonic/gin` | Router/framework HTTP |
| `github.com/jackc/pgx/v5` | Driver/pool Postgres |
| `github.com/joho/godotenv` | Carrega `.env` no boot |
| `golang.org/x/time` | Token bucket do rate limit |

### Wiring (`cmd/api/main.go`)

1. `config.Load()` — lê env (com fallback `.env`).
2. `postgres.NewPool(ctx, cfg.DSN())` — abre e faz ping no pool pgx.
3. `WeatherStationRepository` sobre o pool.
4. Services: `GeocodeService(nominatim)`, `PluvialService(stationRepo)`, `SolarService(stationRepo)` e `StationService(stationRepo)`.
5. `rainhttp.NewServer(geocodeSvc, pluvialSvc, solarSvc, stationSvc, origins)` monta o router Gin.
6. `net/http.Server` (ReadTimeout 5s, WriteTimeout 10s), com graceful shutdown em SIGINT/SIGTERM (timeout de 10s).

## Domain model

`PluvialEconomy` e `SolarEconomy` (`internal/domain/`) são resultados montados em memória, sem id nem dono: área ou sistema, período, `CreatedAt`, `StationCode`, `DistanceKm` e os meses.

```go
// internal/domain/weather_station.go
type WeatherStation struct {
	Code      string
	Name      string
	Latitude  float64
	Longitude float64
	UF        string
	CreatedAt time.Time
}

// StationMonthlyRainfall é uma linha já compilada pelo inmet-rain-ingestor —
// um valor por mês/estação. rain-saver nunca agrega leituras brutas.
type StationMonthlyRainfall struct {
	StationCode string
	Year        int
	Month       int
	RainfallMM  float64
}
```

## Endpoints HTTP

Middleware global: `gin.Recovery()`, CORS (`CORS_ALLOWED_ORIGINS`, só `GET`/`POST` e o header `Content-Type`) e limite de 1MB no corpo. Todas as rotas são públicas.

| Método | Rota | Descrição |
|---|---|---|
| GET | `/openapi.yaml`, `/docs`, `/healthz` | Spec, Swagger UI e liveness |
| GET | `/estacoes` | Todas as estações, ordenadas por código |
| POST | `/geocode` | Endereço → coordenadas; 200, 400, 422, 503 (`geocoding…`) |
| POST | `/pluvial-economy` | Captação mensal; 200, 400, 503 |
| POST | `/solar-economy` | Geração mensal; 200, 400, 503 |

Os corpos e respostas estão em `internal/http/openapi.yaml`. Campos desconhecidos são rejeitados com 400. Envelope de erro: `{"error": "<mensagem>"}`.

**Rate limit** (`ratelimit.go`): token bucket em memória por IP, só nos `POST`. `/geocode` tem rajada 5 e 10/min; os cálculos dividem um balde de rajada 20 e 60/min; acima disso, 429. O IP é o último item de `X-Forwarded-For` (acrescentado pelo ingress), senão o da conexão. Isso supõe um proxy na frente; sem ele o header pode ser forjado.

## Lógica de negócio (`internal/service/`)

### `GeocodeService`
Apara os campos, põe a UF em maiúsculas e chama o `geocoding.Geocoder` (`ErrNotFound` → `ErrAddressNotFound`; outras falhas → `ErrGeocodingUnavailable`). O handler limita a chamada a 8s, abaixo do `WriteTimeout`.

### `PluvialService` — o núcleo da lógica de negócio

`Calculate(ctx, latitude, longitude, areaM2)`:
1. `stations.Nearest(lat, lon)` — busca a estação mais próxima (Haversine, ver seção de repositórios); `ErrNotFound` → `service.ErrNoStationAvailable`.
2. `stations.MonthlyRainfall(stationCode, 12)` — busca até os últimos 12 meses já agregados (populados pelo `inmet-rain-ingestor`); **rain-saver nunca agrega dado bruto**.
3. Monta `PluvialEconomy` com janela móvel de 1 ano (`PeriodStart = now - 1 ano`, `PeriodEnd = now`), `StationCode`, `DistanceKm` arredondado a 2 casas.
4. **Fórmula de captação**: `CapturedLiters = round(areaM2 × rainfall_mm, 2)` por mês — 1mm de chuva sobre 1m² = 1 litro (`Volume(L) = Área(m²) × Chuva(mm)`), sem coeficiente de eficiência/perda — corresponde à física padrão usada no backend antigo (GreenTech).
Nada é gravado.

### `SolarService`

`Calculate(ctx, latitude, longitude, panelPowerW, panelCount, tariff)` segue o mesmo fluxo, com duas diferenças:
- Usa `stations.NearestWithSolar`, que só considera estações com um **ano completo** em `station_monthly_solar`: os 12 meses mais recentes da estação, seguidos. Muitas estações medem chuva mas não têm piranômetro funcionando, e o ingestor descarta os meses de sensores com defeito (trava de plausibilidade por índice de claridade), então a estação usada pode não ser a mesma do cálculo pluvial. Exigir 12 meses *seguidos* (e não 12 linhas quaisquer) evita que um buraco faça a janela cobrir 13 meses e distorça o total anual. Sem nenhuma → `ErrNoSolarStationAvailable`.
- **Fórmula**: `kWp = W × qtd / 1000` e `GeneratedKWh = round(kWp × avg_daily_kwh_m2 × dias_no_mês × (1 − 0,15), 2)`. A irradiação média diária em kWh/m²/dia equivale às horas de sol pleno, porque a potência nominal da placa é medida a 1000 W/m². O cálculo usa o plano horizontal, sem inclinação/orientação. A perda (`solarLossFactor`) vai em cada resposta.

### Erros sentinela
`ErrNoStationAvailable`, `ErrNoSolarStationAvailable`, `ErrAddressNotFound` e `ErrGeocodingUnavailable` (`errors.go`).

### Geocodificação (`internal/geocoding/`)
`Geocoder` é uma interface; a implementação é `Nominatim` (OpenStreetMap). Usa a busca estruturada (`street`, `city`, `state`, `countrycodes=br`) do mais preciso para o menos: rua com número → rua sem número → centro da cidade, parando no primeiro resultado. O centro da cidade é impreciso, mas basta para escolher a estação INMET mais próxima. O **CEP não é enviado**: a cobertura de CEP do Nominatim no Brasil é ruim e incluí-lo faz consultas boas voltarem vazias. Respeita a política de uso da instância pública — no máximo 1 requisição/s (limitador no processo) e `User-Agent` identificável (`GEOCODER_USER_AGENT`); timeout de 5s.

## Repositórios (`internal/repository/postgres/`)

- **`WeatherStationRepository`** (`weather_stations`, `station_monthly_rainfall`, somente leitura — populadas pelo `inmet-rain-ingestor`):
  ```sql
  -- Haversine em SQL puro: ~1000 estações torna um full scan + ORDER BY
  -- barato o suficiente para não justificar PostGIS.
  SELECT code, name, latitude, longitude, uf, created_at,
      (6371 * acos(cos(radians($1)) * cos(radians(latitude))
        * cos(radians(longitude) - radians($2))
        + sin(radians($1)) * sin(radians(latitude)))) AS distance_km
  FROM weather_stations
  ORDER BY distance_km ASC
  LIMIT 1
  ```
  `MonthlyRainfall(code, n)`: subquery pega as `n` linhas mais recentes (`ORDER BY ... DESC`), a query externa reordena cronologicamente — não assume que a tabela tem exatamente N linhas, mantendo o rain-saver desacoplado da política de retenção do lado de ingestão.
  `NearestWithSolar` é a mesma Haversine restrita às estações cujos 12 meses mais recentes de `station_monthly_solar` estão todos presentes (contador `year*12+month`, então virada de ano não quebra a sequência); `MonthlySolar(code, n)` espelha `MonthlyRainfall`.

## Schema do banco (migrations, em ordem)

Só as tabelas de estações são lidas hoje. `enderecos`, `pluvial_economy*` e `solar_economy*` ficaram sem uso desde o fim do login; uma migration futura pode removê-las.

**`000001_init_schema.up.sql`** — endereços + log de cálculos:
```sql
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- user_id referencia um usuário de outro serviço (go-auth-service) — sem
-- FK local, por design (fronteira de serviço/banco separada).
CREATE TABLE enderecos (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL,
    logradouro text NOT NULL,
    number     text NOT NULL,
    cep        text,
    latitude   double precision NOT NULL,
    longitude  double precision NOT NULL,
    cidade     text,
    estado     text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_enderecos_user_id ON enderecos(user_id);

-- Log append-only: cada cálculo insere uma linha nova em vez de upsert,
-- então um histórico de cálculos sai "de graça" no futuro.
CREATE TABLE pluvial_economy (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    endereco_id  uuid NOT NULL REFERENCES enderecos(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL,
    area_m2      double precision NOT NULL,
    period_start date NOT NULL,
    period_end   date NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_pluvial_economy_endereco_id ON pluvial_economy(endereco_id);
CREATE INDEX idx_pluvial_economy_endereco_created_at ON pluvial_economy(endereco_id, created_at DESC);

CREATE TABLE pluvial_monthly_captation (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    pluvial_economy_id uuid NOT NULL REFERENCES pluvial_economy(id) ON DELETE CASCADE,
    year               int NOT NULL,
    month              int NOT NULL CHECK (month BETWEEN 1 AND 12),
    rainfall_mm        double precision NOT NULL,
    captured_liters    double precision NOT NULL,
    UNIQUE (pluvial_economy_id, year, month)
);
CREATE INDEX idx_pluvial_monthly_captation_economy_id ON pluvial_monthly_captation(pluvial_economy_id);
```

**`000002_weather_stations.up.sql`** — dados de referência do INMET + link com `pluvial_economy`:
```sql
-- weather_stations e station_monthly_rainfall são populadas por um
-- processo de ingestão externo (inmet-rain-ingestor) — este serviço só lê.
CREATE TABLE weather_stations (
    code       text PRIMARY KEY,
    name       text NOT NULL,
    latitude   double precision NOT NULL,
    longitude  double precision NOT NULL,
    uf         text,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE station_monthly_rainfall (
    station_code text NOT NULL REFERENCES weather_stations(code) ON DELETE CASCADE,
    year         int NOT NULL,
    month        int NOT NULL CHECK (month BETWEEN 1 AND 12),
    rainfall_mm  double precision NOT NULL,
    PRIMARY KEY (station_code, year, month)
);

ALTER TABLE pluvial_economy
    ADD COLUMN station_code text REFERENCES weather_stations(code),
    ADD COLUMN distance_km  double precision;
```

**`000003_endereco_bairro.up.sql`** — `ALTER TABLE enderecos ADD COLUMN bairro text NOT NULL DEFAULT ''` (bairro vindo do ViaCEP, só exibição).

**`000004_solar.up.sql`** — `station_monthly_solar (station_code, year, month, avg_daily_kwh_m2, valid_days)`, escrita pelo `inmet-rain-ingestor`, e o log append-only `solar_economy` + `solar_monthly_generation`, que espelha o pluvial. Precisa rodar **antes** do ingestor novo: sem a tabela, a transação de cada estação falha, e nem a chuva é gravada.

**`000005_solar_tariff.up.sql`** — `solar_economy.tariff_brl_per_kwh` (nullable): o preço do kWh informado pelo usuário. Aditiva; cálculos antigos ficam sem tarifa.

`scripts/seed_dev_stations.sql` **não é uma migration** — fixture de dev que insere 2 estações reais do INMET (`A701` São Paulo - Mirante, `A652` Belo Horizonte - Cercadinho, **atenção**: no catálogo real do INMET o código `A652` na verdade corresponde a "Rio de Janeiro - Forte de Copacabana", não Belo Horizonte — o seed de dev usa esse código com um nome/cidade fictícios só para teste) com chuva mensal sintética, para exercitar o read path sem depender do `inmet-rain-ingestor`.

## Configuração (`internal/config/config.go`)

| Env var | Default |
|---|---|
| `PORT` | `8081` |
| `DATABASE_URL` | `""` (se setado, usado verbatim, tem prioridade) |
| `POSTGRES_HOST` | `localhost` |
| `POSTGRES_PORT` | `5433` |
| `POSTGRES_USER` | `rainsaver` |
| `POSTGRES_PASSWORD` | `rainsaver` |
| `POSTGRES_DB` | `rainsaver` |
| `CORS_ALLOWED_ORIGINS` | `""` (CORS desligado); lista separada por vírgula, ex. `http://localhost:5173` |
| `GEOCODER_URL` | `https://nominatim.openstreetmap.org` |
| `GEOCODER_USER_AGENT` | `rain-saver (+https://github.com/Davi-OS/rain-saver)` — obrigatório pela política do Nominatim |

## Build & Deploy

- **Dockerfile** (multi-stage): builder `golang:1.25-alpine`; todas as dependências são públicas, então `docker build -t rain-saver .` não precisa de credencial.
  Runtime: `alpine:3.20`, usuário não-root `appuser` (uid 10001), `EXPOSE 8081`.
- **docker-compose.yml**: só o serviço `postgres` (a API roda via `go run`/binário, fora do compose), porta `5433:5432`.
- **CI/CD** (`.github/workflows/docker-publish.yml`):
  - `test` roda em todo push e PR (Postgres 16 de serviço, migrations, `go test ./...`).
  - Na `main`, `preflight` lista no resumo as migrations alteradas desde a última release, e `release` fica parado no environment `production` até alguém clicar em **Approve**. Depois do clique: bump do `VERSION` (commit `[skip ci]`), build `linux/amd64`, push `latest` + `vX.Y.Z` no Docker Hub, login na Azure por OIDC, `az containerapp update` com a tag explícita e verificação do `/healthz`. Rejeitar não consome versão nem publica nada.
  - Migrations **não** rodam na pipeline: continuam manuais e antes do Approve.
  - Setup único (environment, secrets, OIDC): `docs/DEPLOY_AZURE.md`, seção 8.

## Testes

- `go test ./...`. Testes de repositório contra Postgres real usam `testutil_test.go`: pool via `TEST_DATABASE_URL`, sem default (antes caía no banco de dev): **skip** se a variável não estiver definida ou o banco não estiver acessível, e **falha** se o nome do banco não terminar em `_test`; usa um **advisory lock** (`573_918_264`) para serializar os testes contra um banco compartilhado, e faz `TRUNCATE ... RESTART IDENTITY CASCADE` antes de cada rodada.
- Testes de service usam fakes em memória (`internal/service/fakes_test.go`) — sem necessidade de banco.
- `internal/http/public_routes_test.go` testa as rotas `POST` com stubs, incluindo o rate limit.

## Setup local (resumo do README)

1. Nenhuma credencial: as dependências são públicas.
2. Copiar `.env.example` → `.env`.
3. `docker compose up -d postgres`; rodar as migrations com `golang-migrate`.
4. Popular dados de estação: `psql ... -f scripts/seed_dev_stations.sql`.
5. `go run ./cmd/api` → `http://localhost:8081` (`/docs`, `/openapi.yaml`, `/healthz`).
