# Decisions — subrouterctl

Why each change to this component was made. Read this before changing the component;
append an entry after landing a change. A few lines per entry, not an essay.

## Template

- **Date:** YYYY-MM-DD
- **Problem:** what was wrong or what was needed
- **Change:** what was done
- **Why this approach:** why this way, and what was rejected
- **Tested:** what it was tested against, and what happened
- **If reverted:** what breaks

## Entries

(none yet — entries are appended going forward, not backfilled)

## 2026-12-01 — render the fields `model show` already captured

- **Problem:** `MarketplaceModel` carries 128 json fields; 92 of them were never
  referenced from `internal/cmd` or `internal/render`. They unmarshalled into the
  struct and were dropped, so an operator picking between six offers of the same
  model could not see cache prices, whether a price was authoritative, the probe
  score or the risk that would make an offer vanish.
- **Change:** `model show` gained grouped rows: pricing contract (authority, version,
  multiplier, strategy, source), the official reference and its provenance, cache
  read/creation/1h prices with effective prices, cache authority, the probe-derived
  availability windows plus 24h/7d/realtime, probe and authenticity scores with their
  sample counts, per-source probe results, risk summary, listing locks, traffic
  volume, `ParamsDoc`, and the staged pending price contract. The list view gained
  two comparative columns: `CACHE/M` and `PROBE`.
- **Why this approach:** the detail block was extracted into `modelDetailFields` so the
  field set is testable without a live API. Related fields were collapsed onto one
  line (44 cache/pricing fields would otherwise be 44 rows) and every boolean was
  folded into the line it qualifies, because a row reading `true` is not actionable.
  Prices carry currency and unit (`per 1M tokens`) since the listing unit is not in the
  payload. Rejected: dumping every field as its own row; printing `PriceContractReference`
  raw (it is the same official-price JSON already summarised, so it renders only when it
  differs).
- **Deliberately not rendered:** `ProviderLogo` (image URL), `IsPublic` (everything
  listed is public), `ReferenceContextLength`/`DetailPath`/`Protocol`/`RoutingRevision`/
  `PrimaryRouteID`/`PlanID`/`SharedPlanID` (internal bookkeeping or duplicates of a shown
  value), the `ProviderCredit*`/`ProviderGuarantee*`/`ProviderDepositUSD`/`ProviderMaxRPM`
  roll-ups and `ProviderDescription` (provider-level, already on `provider show`),
  `PlatformOfficial`/`Subscribed`/`ModelAnimationDemoEligible` (flags with no operator
  meaning). Also dropped: the four `*_discount_rate` fields and `OfficialDiscount` — see
  the next bullet.
- **Measured reason the discount fields are not rendered:** they do not reconcile with the
  listed prices. Live row 19534 has `cache_read_price` 0.0028 against an official
  0.003 (≈6.7% off) while `cache_read_discount_rate` reports 100, and
  `official_discount_percent` is -86.27 where the input price is only 6.7% below the
  official one. Labelling those as "percent off" would be false, and the gap is already
  visible by comparing the listed and official prices side by side.
- **Tested:** `go test ./...` green, including 14 new tests in
  `internal/cmd/model_test.go` pinning each group, the "no score without its sample
  count" rule, the omission list, and the two new columns. Verified against the live API
  on offer 19534 (LingAI deepseek-v4.1-flash-1017) and `model list --search`.
- **If reverted:** `model show` drops back to headline prices and uptime, and an operator
  comparing offers loses cache pricing, price authority, probe sampling and risk.
