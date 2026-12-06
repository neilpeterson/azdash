# testdata

Shared fixtures. Everything here uses placeholder resource IDs (`<subscription-id>`, `<apim>`, …); never commit real IDs.

- `azure/`: recorded Azure responses (metrics list, Log Analytics query), replayed through the real SDK clients with a fake transport.
- `dashboards/`: dashboard files for tests.
- `golden/`: expected frames (ANSI stripped); refresh with `go test ./... -update`.
