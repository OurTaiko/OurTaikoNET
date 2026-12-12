#!/bin/sh
# Writes contracts/openapi.yaml from contracts/openapi.base.yaml and the routes declared
# through internal/web/operations (internal/apispec). Run it after changing either.
set -eu
cd "$(dirname "$0")/.."
go run ./tools/openapi
