# ETCD Studio — atalhos de desenvolvimento. `make` lista os alvos.

BIN      := bin/etcd-studio
FRONTEND := frontend
COMPOSE  := docker compose -f dev/docker-compose.yml

.DEFAULT_GOAL := help
.PHONY: help deps dev build run dist test test-race vet lint typecheck test-web contrast check bindings seed site site-themes etcd-up etcd-down clean

help: ## Lista os alvos
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

deps: ## Instala as dependências do frontend
	cd $(FRONTEND) && npm install

dev: ## Roda em modo desenvolvimento (hot reload)
	wails3 dev -config ./build/config.yml

build: bindings ## Build de produção → bin/etcd-studio
	cd $(FRONTEND) && npm run build
	go build -tags production -trimpath -ldflags "-s -w" -o $(BIN) .

run: build ## Builda e executa o app
	./$(BIN)

test: ## Testes do backend (inclui etcd embutido)
	go test ./...

test-race: ## Testes com detector de corrida
	go test -race ./...

vet: ## go vet
	go vet ./...

lint: ## golangci-lint
	golangci-lint run ./...

typecheck: ## Typecheck do frontend
	cd $(FRONTEND) && npm run typecheck

test-web: ## Testes do frontend (Vitest)
	cd $(FRONTEND) && npm test

contrast: ## Contraste AA dos 15 temas
	cd $(FRONTEND) && npm run -s contrast

check: vet lint test-race typecheck test-web contrast ## Tudo o que roda antes de um commit (= CI)

bindings: ## Regenera os bindings TypeScript
	wails3 generate bindings -clean=true -ts -i

etcd-up: ## Sobe o etcd de desenvolvimento (localhost:12379)
	$(COMPOSE) up -d

etcd-down: ## Derruba todos os etcd de desenvolvimento
	$(COMPOSE) --profile cluster --profile tls --profile ssh down

seed: ## Grava chaves de demonstração em /demo/ no etcd de desenvolvimento
	go run ./cmd/seed -clean -services 20

dist: ## Pacotes Linux (DEB, RPM, AppImage) e Windows portable em dist/ (VERSION=x.y.z)
	scripts/dist.sh frontend
	scripts/dist.sh linux
	scripts/dist.sh windows amd64
	scripts/dist.sh windows arm64
	scripts/dist.sh sums

clean: ## Remove binários e artefatos de build
	rm -rf bin dist $(FRONTEND)/dist

site-themes: ## Copia os temas do app para o site (site/themes.js)
	node --experimental-strip-types --no-warnings scripts/site-themes.mts > site/themes.js

site: ## Serve o site em http://localhost:8090
	python3 -m http.server 8090 --directory site
