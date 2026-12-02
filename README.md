# nexuspay-gateway

**The NexusPay hub.** This repository runs the **Source and Destination Gateways** and the **`nexuspay` chaincode** that move a cross-border instant payment between two domestic payment systems (IPSs), following BIS Project Nexus. They run on **Drunix**, NPCI's Hyperledger Fabric fork, which this repository also contains, unchanged.

All NexusPay code is in [`nexuspay-network/`](nexuspay-network/README.md). Everything else in this repository is Drunix.

## What it does

A Source IPS sends a payment (pacs.008) to its **Source Gateway**. The chaincode on the ledger checks it, converts it at the FXP's quoted rate, and releases it. The **Destination Gateway** delivers it to the Destination IPS and brings the answer (pacs.002) back. If a HIGH-priority payment gets no answer within **60 seconds**, the hub cancels it on both sides.

Concretely, on this branch the hub:

1. **Validates** every incoming ISO 20022 message against the Nexus XSDs. A message that fails gets HTTP 400 and never reaches the ledger.
2. **Applies the Nexus payment rules in chaincode**, rejecting failures with pacs.002 RJCT and the spec's reason codes (DUPL, BE19, CURR, AGNT, FF02, DS04, AM09, RC11, AM02, DNOR, CNOR, AG02, AB06). The checks are:
   - duplicates
   - charge bearer and currencies
   - the quote: it exists, is unexpired, and the rate, amount, FX agent and intermediary agents match
   - minimum and maximum amounts
   - the Destination PSP fee, recomputed on the ledger
   - onboarded PSPs
   - priority support
   - the 60-second window
3. **Converts** the payment (EUR 98.50 × 1.37740000 = SGD 135.67) and builds the destination-leg pacs.008 with new IDs, the destination clearing system and the intermediary agents moved.
4. **Delivers** messages to each IPS's own endpoints over mTLS, with retries. It signs every ledger transaction with the calling organisation's own Fabric identity.
5. **Runs the 60-second rule:**
   - HIGH payment with no answer in time: camt.056 (DS24) to the destination and pacs.002 RJCT (AB05) to the source.
   - HIGH payment accepted in time: confirmed to both sides.
   - NORM payment: may stay PDNG.
6. **Quotes** FX for the Source IPS from FXP rates (valid 600 s, capped to both countries' limits) and **notifies the FXP** of completed payments with a signed callback.
7. **Resolves proxies and accounts** (acmt.023 / acmt.024): a proxy goes to the destination's proxy directory, then optionally to the Destination PSP for account verification. The answer comes back to the Source IPS; on failure it is a negative answer with the spec's codes.
8. **Prices with FXP tiers and PSP relationships**, accepts payments where the **Source PSP does its own FX**, and serves **reference data**: countries, address types and inputs, the institutions directory, fee formulas and fees-and-amounts.
9. **Investigates** payments without a final status:
   - answers the Source IPS's pacs.028 from the ledger
   - chases the Destination IPS with pacs.028 (after 4 minutes, then every 6 hours up to 30 hours)
   - opens Service Desk tickets (no answer after 1 hour, still PDNG after 24 hours)
   - records the camt.029 answer to a cancellation
   - links **returns** to their original payment
10. **Reports:** each IPS gets its daily **camt.054** and each FXP its daily report, closed automatically after each Nexus Day. The hub also serves the operational data feed, track and trace, FXP summaries and **service requests**.

Personal data (names, accounts, proxies) never goes into shared ledger state. Full messages are stored only in the private data collection of the IPS they belong to. The gateways keep no database; every payment, quote, lookup and timer is on the ledger.

## What is on this branch

| Phase | Adds | Status |
|---|---|---|
| 1 | Payments: validation, rules, quotes, FX, fees, transformation, 60-second window, status reports, FXP callback | ✅ done |
| 2 | Proxy and account lookups (acmt.023 / acmt.024) | ✅ done |
| 3 | FXP rates by account, tiers, PSP relationships, PSP own FX, reference data APIs | ✅ done |
| 4 | pacs.028 status requests, investigations and tickets, camt.029, returns | ✅ done |
| 5 | Daily camt.054 and FXP reports, operational feed, track and trace, service requests | ✅ done |

## Endpoints at a glance

| Called by | Endpoint | Gateway module |
|---|---|---|
| Source IPS | `POST /v1/iso20022/pacs008`, `POST /v1/iso20022/acmt023`, `POST /v1/iso20022/pacs028`, `GET /v1/quotes`, `GET /v1/fee-formulas/…`, `GET /v1/fees-and-amounts/…` | source |
| Destination IPS | `POST /v1/iso20022/pacs002`, `POST /v1/iso20022/acmt024`, `POST /v1/iso20022/camt029` | destination |
| FXP | `/v1/rates`, `/v1/tiers`, `/v1/relationships/…`, `/v1/fxp-transaction-report`, `/v1/fxp-transaction-summary`, `/v1/fxp-track-and-trace/{uetr}` | source |
| Any participant | `GET /v1/countries[/{code}]`, `…/address-types-and-inputs`, `/v1/fin-insts/…`, `POST /v1/iso20022/admi002`, `GET /v1/connectivity/heartbeat`, `/v1/operational-transactions`, `/v1/track-and-trace/{uetr}`, `/v1/camt054`, `POST /v1/service-requests` | both |

The hub sends to each IPS: pacs.008, pacs.002, acmt.023, acmt.024, camt.056, pacs.028 and admi.002, at `<endpoint>/iso20022/<message>`. It sends to each FXP: `PAYMENT_COMPLETED` at `<endpoint>/v1/nexus/payment-notifications`.

## Where things are

| Path | What |
|---|---|
| `nexuspay-network/chaincode/` | The `nexuspay` chaincode: every Nexus rule (`model`), dispatch (`api`), Fabric adapter (`contract`) |
| `nexuspay-network/gateway/` | `core` (shared plumbing), `source` and `destination` (the two modules, separately deployable), `fabric` (ledger client), `e2e` (end-to-end tests) |
| `nexuspay-network/nexus/` | ISO 20022 validation and building, money, Nexus identifiers |
| `nexuspay-network/cmd/` | Binaries: `chaincode`, `gateway` (both modules), `source-gateway`, `destination-gateway`, `nexusctl` (admin CLI) |
| `nexuspay-network/configtx/`, `organizations/`, `collections/`, `seed/` | Network (six organisations, three Raft orderers), private data, example reference data |
| everything else | Drunix (unchanged) |

## Quick start

```bash
cd nexuspay-network
go test ./nexus/... ./chaincode/model ./gateway/core ./gateway/e2e   # rules + both gateways end to end, no Fabric needed
scripts/testnet.sh up && scripts/testnet.sh deploy                   # Drunix test network, YugabyteDB, chaincode as a service
```

The [nexuspay-network README](nexuspay-network/README.md) has the full detail: flows, every API, the chaincode functions and rules in order, configuration, deployment on AWS, and what is not verified yet.

| NexusPay repo | Participant |
|---|---|
| `nexuspay-gateway` (this repo) | The hub: gateways, chaincode, network, Drunix |
| `source-ips-operator`, `destination-ips-operator`, `fxp` | IPS operators and FX provider: Fabric organisations connected through the gateways |
| `source-sap`, `destination-sap` | Settlement Access Providers: their own Fabric organisations |
| `source-psp`, `destination-psp` | PSPs, connected through their IPS |

The rest of this README is Drunix's own documentation.

---

## Drunix : Performant, enterprise-grade blockchain platform

[![NPCIOSS Lifecycle](https://img.shields.io/badge/oss_lifecyce-active-green)](OSSMETADATA)
![GitHub  go.mod Go version](https://img.shields.io/github/go-mod/go-version/npci/drunix?cache-control=no-cache)

<img alt="Drunix" src="./docs/images/logo.jpeg" width="250"/>

Drunix is an open-source, enterprise-grade blockchain platform designed to help organisations build and scale tokenization platforms, digital asset ecosystems and multi-organisation networks. Drunix is a high-performance distributed ledger platform built as an enhanced fork of Hyperledger Fabric.


## Features
- [x] Segregated responsibility for peers
- [x] SQL database support for on-chain storage
- [x] Reduced network calls for private data sharing
- [x] Stateless transaction validation service
- [x] Backwards compatible with HLF v2.5.x

More details can be found in [architecture changes](docs/drunix-arch.md)

## Samples

Refer to our sample [test network](drunix-network/test-network/README.md) for running Drunix blockchain network in your local machine

## Disclaimer

This program is free software: you can redistribute it and/or modify it under the terms of Apache License, Version 2.0(Apache-2.0).
This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See Apache License, Version 2.0(Apache-2.0) for more details. 

## Acknowledgments and Credits

This project is a fork of the original [Hyperledger Fabric](https://github.com/hyperledger/fabric) developed by [LF Decentralized Trust](https://www.lfdecentralizedtrust.org/projects/fabric).

We are incredibly grateful for their hard work. This fork builds upon their codebase to add support for features like SQL store as on-chain storage, stateless validation service, separation of endorsement and committing peers.

The original code is licensed under the **Apache License, Version 2.0(Apache-2.0)** (see the accompanying LICENSE file for details).

## License

Drunix source code files are made available under Apache License, Version 2.0(Apache-2.0), located in the LICENSE file







