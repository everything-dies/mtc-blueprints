// Package blueprints contains blueprints.
package blueprints

//go:generate go tool mtc -schema store
//go:generate go tool sqlc generate -f store/sqlc.yaml
//go:generate go tool mtc -tables store
//go:generate go tool mtc
