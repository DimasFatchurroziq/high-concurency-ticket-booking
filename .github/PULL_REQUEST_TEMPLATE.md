## Summary

Describe the changes in this pull request and link any related issue.

## Checklist

- [ ] `sqlc generate` has been run if `db/queries/*.sql` changed (generated files in `internal/platform/database/sqlc/` were not manually edited)
- [ ] Module isolation preserved (no cross-module `repository` or `delivery` imports)
- [ ] `go vet ./...` and `go build ./...` pass
- [ ] `go test -race -count=1 ./...` passes
- [ ] No secrets or `.env` files are included in this PR
