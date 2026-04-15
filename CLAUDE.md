# rogare

A Go-first tool for continuous specification, observation, and drift detection in Go codebases.

CLI tool: `rog` (or `rogare`)

## Project Structure

- **Top-level package** (`github.com/apg/rogare`): Contract library primitives (`Require`, `Ensure`, `Assert`, etc.) — typed no-ops that compile under standard `go` tooling.
- **`cmd/rog/`**: Main binary entry point.
- **`internal/`**: All implementation packages. Not importable by external consumers.

## Architecture Decision Records

All significant design and implementation decisions must be recorded as ADRs in `docs/adrs/`.

- Use the format: `NNNN-title-slug.md` (e.g., `0001-contract-library-api.md`)
- Each ADR should include: Title, Status (proposed/accepted/deprecated/superseded), Context, Decision, Consequences
- Reference the ADR number in commit messages and code comments when relevant
- Superseded ADRs are not deleted — they are marked as superseded with a pointer to the replacement

## Development

- See `spec.md` for the full product and design specification
- See `PLAN.md` for the implementation plan and phasing
