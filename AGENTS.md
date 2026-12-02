# AGENTS.md

Instructions for coding agents and contributors working in this repository.

## What this is

`terraform-provider-dosecrets` is a Terraform provider (type `dosecrets`)
for DigitalOcean Secrets Manager, written in Go with the Terraform Plugin
Framework and the `godo` API client.

- `main.go` serves the provider.
- `internal/provider/` holds the provider, its resources, ephemeral
  resources, data sources and their tests.
- `.github/workflows/ci.yml` runs CI.

## Rules

- **This repository is public.** It must never contain customer data,
  customer or project names, credentials, tokens, API keys, internal
  hostnames or internal URLs, or links to private repositories or internal
  systems. This applies to code, tests, test fixtures, examples, docs,
  commit messages and pull request text.
- Tests use fake tokens and local test servers. Real tokens come only from
  the environment (`DIGITALOCEAN_TOKEN` or `DIGITALOCEAN_ACCESS_TOKEN`) and
  are used only by acceptance tests.
- Secret values must never be written to Terraform state, plan or logs.
- Authentication and the API endpoint mirror the official DigitalOcean
  provider: `token`, `DIGITALOCEAN_TOKEN`, `DIGITALOCEAN_ACCESS_TOKEN`,
  `api_endpoint`, `DIGITALOCEAN_API_URL`.
- Do not change `.github/workflows/`, release configuration or dependency
  versions unless the task asks for it.
- Acceptance tests must never run on pull requests.

## Commands

Requires Go (version from `go.mod`) and golangci-lint v2.
All commands run from the repository root.

```sh
go build ./...              # build
go test ./...               # unit tests (acceptance tests are skipped)
golangci-lint run           # lint, configuration in .golangci.yml
golangci-lint fmt           # format (gofmt, goimports)
go mod tidy -diff           # check go.mod and go.sum are tidy
```

Acceptance tests create real resources in a DigitalOcean account. Run them
only against a sandbox project and only when asked:

```sh
TF_ACC=1 DIGITALOCEAN_TOKEN=... go test -count=1 -run '^TestAcc' ./...
```

They need the Terraform CLI (1.11 or newer) on `PATH`. Name acceptance
tests `TestAcc...` so CI selects them.

## CI

On pull requests: build, unit tests, `go mod tidy -diff`, golangci-lint
and a gitleaks secret scan of the git history. Acceptance tests run only on
pushes to `main` and on manual dispatch of `main`, in the GitHub
environment `acceptance` with its secret `DIGITALOCEAN_TOKEN` (never on
pull requests, other branches or tags). Do not add other secrets or triggers to that job.

## Conventions

- Write a failing test first; unit tests must not need network access or
  credentials.
- Keep changes small and in scope; one pull request per change.
- Commit messages and pull requests in English.
