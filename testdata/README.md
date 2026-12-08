# testdata

Shared fixtures. Everything here uses placeholder resource IDs (`<subscription-id>`, `<apim>`, …); never commit real IDs.

- `azure/`: recorded Azure responses (metrics list, Log Analytics query), replayed through the real SDK clients with a fake transport.
- `golden/`: screens rendered at a fixed time and size, compared as plain text (`demo.txt` is the demo dashboard; `go test ./cmd/termetry -update` rewrites it).
