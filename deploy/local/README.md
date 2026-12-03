# Stack local

Sobe o rain-saver com o Postgres dele, as migrations e as estações de dev.

```sh
cd deploy/local
./build.sh                    # compila o binário no host (ver abaixo)
docker compose up --build -d
docker compose down -v        # -v apaga o banco
```

Pré-requisitos: Go e Docker Compose v2. A API fica em `http://localhost:8081`
(`RAIN_SAVER_PORT`), com Swagger em `/docs`. O CORS libera
`http://localhost:5173` (`CORS_ALLOWED_ORIGINS`). A geocodificação usa o
Nominatim público, então precisa de internet (o serviço usa DNS 1.1.1.1/8.8.8.8
para isso). O banco não é exposto no host.

`scripts/seed_dev_stations.sql` carrega duas estações INMET com chuva sintética.

## Por que o binário é compilado no host

Builds Docker precisam de DNS para o `go mod download`, que falhou de forma
intermitente com o DNS padrão do Docker. O `build.sh` compila com o toolchain
e o cache de módulos do host, e a imagem só copia o binário.
Por isso, o `Dockerfile` de produção não é exercitado aqui. Rode `./build.sh`
de novo sempre que mudar código Go.
