# azdash prototype (throwaway)

Ideation prototypes for azdash. Not part of the real build: this folder has its own `go.mod`, and it will be deleted once azdash is rebuilt from [docs/spec.md](../docs/spec.md). Until then it's a working reference for the spec.

- `live/`: the main prototype. Live, read-only Azure Monitor metrics and Log Analytics logs for a Front Door profile and an APIM instance: a 2×2 chart grid plus a log table, chart styles including Kitty-graphics pixels, zoom, drill-in, sorting, themes and a mock agent chat.
- `.` (root): the first visual mockup with fake Front Door data and no Azure calls.

```bash
cd prototype
go run ./live -afd <front-door-profile-resource-id> -apim <apim-service-resource-id>
go run .    # the fake-data mockup
```

`live` reads the resource IDs from `AZDASH_AFD` and `AZDASH_APIM` when the flags are omitted, and signs in with `az login`. Press `?` for keys.
