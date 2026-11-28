# nexuspay-network: NexusPay on Drunix

Everything NexusPay-specific in this repository: the network configuration, the `nexuspay`
chaincode and the Source and Destination gateways. Drunix's own code and its `drunix-network/`
samples are not changed.

```mermaid
flowchart LR
  SIPS[Source IPS] -- "M2 pacs.008 / quotes" --> SG[Source Gateway]
  FXP[FX Provider] -- "M8 rates" --> SG
  SG -- "SubmitPayment, CreateQuotes" --> L[(nexuspay chaincode on Drunix, YugabyteDB state)]
  DG[Destination Gateway] -- "RecordStatus, ExpireDue every 1 s" --> L
  L -- "chaincode events" --> SG
  L -- "chaincode events" --> DG
  DG -- "M4 pacs.008, camt.056" --> DIPS[Destination IPS]
  DIPS -- "M4 pacs.002" --> DG
  SG -- "M2 pacs.002 / admi.002" --> SIPS
  SG -- "PAYMENT_COMPLETED (signed)" --> FXP
```

The rules are in the chaincode; the gateways hold no database and no business logic. They check
the XML against the Nexus schemas, sign ledger transactions with the calling organisation's own
Fabric identity, and deliver what the chaincode releases. The two gateway modules meet only on the
ledger, so each can be deployed alone or both in one process.

## Delivery plan

| Phase | Scope | Status |
|---|---|---|
| 1 | Payments: quotes, FX, fees, validation, transformation, 60-second window, status reports, FXP notifications | done |
| 2 | Proxy and account lookups (acmt.023 / acmt.024) | done |
| 3 | Reference data APIs, FXP tier and PSP improvements, rates by IA account, PSPs' own FX | |
| 4 | Investigations: pacs.028, camt.056 / camt.029, returns; overdue NORM payments | |
| 5 | Operations reports and feeds (camt.054, transaction lists, track and trace) | |

## Organisations

| Organisation | MSP ID | Who |
|---|---|---|
| NexusPay orderer | `NexusPayOrdererMSP` | Technical operator: 3 Raft orderers |
| NexusPay | `NexusPayMSP` | Technical operator (the hub): runs the gateways and the timers |
| Source IPS / Destination IPS | `SourceIPSMSP`, `DestinationIPSMSP` | IPS operators; their PSPs are onboarded under them |
| FX Provider | `FXPMSP` | Publishes rates, receives payment notifications |
| Source SAP / Destination SAP | `SourceSAPMSP`, `DestinationSAPMSP` | Settlement Access Providers holding the FXP's accounts |

Each peer organisation has Drunix's split peer: `lp0` (lite peer, endorses), `cp0` (committing
peer) and `vs0` (validation service). Every gateway plays both roles: Source for outgoing
payments, Destination for incoming ones.

## Chaincode `nexuspay`

| Function | Caller | What it does |
|---|---|---|
| `Configure` | operator, once | Records the hub organisation |
| `PutCountry`, `PutFXP`, `PutFXPAccount` | hub | Reference data (one IPS per country) |
| `PutPSP` | hub or the country's IPS | Onboard a PSP |
| `PublishRate`, `WithdrawRate` | FXP | Base rate per corridor, exactly 8 decimals |
| `CreateQuotes` | source IPS | A quote per eligible FXP, valid 600 s, capped to both countries' maximums |
| `SubmitPayment` | source IPS | pacs.008 in transient field `pacs008`: format rules → admi.002; business rules → pacs.002 RJCT (DUPL, BE19, CURR, AGNT, FF02, DS04, AM09, RC11, AM02, DNOR, CNOR, AG02, AB06); otherwise the transformed pacs.008 for the destination IPS |
| `RecordStatus` | destination IPS | pacs.002 in transient field `pacs002`: first response wins; PDNG only for NORM; ACWP shown to the source as ACCC; HIGH acceptances get a leg-5 ACCC confirmation |
| `SubmitLookup` | source IPS | acmt.023 in transient field `acmt023`: format rules → admi.002; DUPL, RC03 (Source PSP), AGNT (country), FF01 (proxy type), RC04 / BNOR / AB08 (Destination PSP unknown, not onboarded, does not verify accounts) → negative acmt.024; otherwise the acmt.023 to the proxy directory (proxy) or the Destination PSP (account) through the Destination IPS |
| `RecordLookupReport` | destination IPS | acmt.024 in transient field `acmt024`: a directory's answer goes on to the Destination PSP when it verifies accounts, else back to the Source IPS; a correlated report that breaks a rule → admi.002 FF02 and a negative acmt.024 DS28 |
| `ExpireDue` | hub (destination gateway, every second) | Past the window: HIGH → camt.056 DS24 to the destination and RJCT AB05 to the source; NORM → flagged overdue; lookups → negative acmt.024 NORR |
| `GetQuote`, `GetFeeFormula`, `GetCountry`, `ListCountries`, `GetPayment`, `GetLookup`, `GetOutbound` | parties | Reads; `GetOutbound` returns a message from the caller's own collection |

A correlated pacs.002 that breaks a usage rule (for example PDNG on a HIGH payment) is refused
with admi.002 FF02 and also ends the payment for the Source IPS with pacs.002 RJCT DS28 (spec 11.6.1).
Lookups record only the outcome and a hash of the resolved account; names and accounts travel in the
two IPSs' private collections and are passed on unchanged (Nexus never masks names: the real name is
for the Source PSP's screening, the display name in `Acct/Nm` is masked by whoever supplies it).
Countries list their accepted `proxyTypes` and their `proxyDirectoryAgent`; PSPs that answer account
verification are onboarded with `accountResolution: true`.

Deadlines and quote expiry are checked against the transaction timestamp, so every endorser
reaches the same result. Public state has no personal data (UETR, status, amounts, rate, quote
ID, agents' IDs); full messages live in the private collection `pdc_<IPS MSP>` of the IPS they
belong to (members: that IPS and `NexusPayMSP`, see `collections/`). Each transaction emits one
`nexuspay` event listing the deliveries and notifications it released.

## Gateway APIs

All calls use mTLS; the client certificate's SHA-256 selects the organisation (`clientCertSha256` in
the config). Errors use the spec's `ErrorApiResponse` (`statusCode` `RJCT`).

| Endpoint | Module | Caller |
|---|---|---|
| `POST /v1/iso20022/pacs008` → 202 | source | Source IPS. 400 if the XML fails the schema; the outcome arrives as pacs.002 or admi.002 |
| `GET /v1/quotes?…&finInstIdType=BICFI&finInstId=…` | source | Source IPS for its PSP |
| `GET /v1/fee-formulas/destination-agent-fee/{country}/{currency}` | source | Source IPS |
| `POST /v1/rates`, `DELETE /v1/rates` (JSON corridor body) | source | FXP |
| `POST /v1/iso20022/acmt023` → 202 | source | Source IPS: proxy or account lookup; the answer arrives as acmt.024 |
| `POST /v1/iso20022/pacs002` → 202 | destination | Destination IPS |
| `POST /v1/iso20022/acmt024` → 202 | destination | Destination IPS (for its proxy directory and PSPs) |
| `POST /v1/iso20022/admi002`, `GET /v1/countries[/{code}]`, `GET /v1/connectivity/heartbeat` | both | participants |

Outgoing: ISO 20022 messages go to `<endpoint>/iso20022/<pacs002|pacs008|acmt023|acmt024|camt056|admi002>` on the
IPS, retried on network errors and 5xx (receivers deduplicate by Message ID). FXPs get
`PAYMENT_COMPLETED` at `<endpoint>/v1/nexus/payment-notifications`, signed with HMAC-SHA256
(RFC 9421) and an RFC 9530 `Content-Digest`. Events are read with a file checkpoint, so a restart
resumes where it stopped (at-least-once delivery).

## Layout

```text
nexuspay-network/
├── nexus/xsd, iso, money, ids        # schema validation, ISO 20022 views and builders, amounts, IDs
├── chaincode/model                   # the rules (tested on an in-memory store)
├── chaincode/api, chaincode/contract # function dispatch; Fabric adapter
├── gateway/core                      # config, mTLS identities, delivery, events, in-memory ledger
├── gateway/source, gateway/destination   # the two modules
├── gateway/fabric                    # core.Ledger over the Fabric Gateway client
├── gateway/e2e                       # both modules over HTTPS against the real chaincode logic
├── cmd/chaincode                     # chaincode (as a service with CHAINCODE_SERVER_ADDRESS)
├── cmd/gateway, source-gateway, destination-gateway, nexusctl
├── contracts/xsd, contracts/samples  # Nexus XSDs and sample messages
├── tools/xsd2json.py                 # compiles the XSDs for nexus/xsd
├── configtx/, organizations/cryptogen/, collections/, seed/
├── Dockerfile                        # chaincode image
├── gateway.Dockerfile                # gateway images (--build-arg GATEWAY=…)
└── scripts/generate.sh, testnet.sh
```

## Build and test

```bash
cd nexuspay-network
go test ./nexus/... ./chaincode/model ./gateway/core ./gateway/e2e   # no network needed
go mod tidy                     # first time, with network: creates go.sum (commit it)
go build ./...
```

## Run

```bash
# Drunix test network, YugabyteDB state DB, chaincode as a service
nexuspay-network/scripts/testnet.sh up
nexuspay-network/scripts/testnet.sh deploy

# Full network material: six organisations, three Raft orderers
make configtxgen cryptogen && export PATH=$PWD/build/bin:$PATH
nexuspay-network/scripts/generate.sh

# Reference data for the worked example (DE → SG)
nexusctl -config gateway.json -as NexusPayMSP Configure
nexusctl -config gateway.json -as NexusPayMSP PutCountry @seed/country-de.json   # and country-sg, fxp, fxp-account-*
nexusctl -config gateway.json -as SourceIPSMSP PutPSP @seed/psp-de.json
nexusctl -config gateway.json -as FXPMSP PublishRate @seed/rate-de-sg.json

# A gateway (see gateway/gateway.example.json)
gateway -config gateway.json
```

Deploy the chaincode with the collections in `collections/collections_config.json` and the
endorsement policy `AND('NexusPayMSP.peer', OR('SourceIPSMSP.peer', 'DestinationIPSMSP.peer', 'FXPMSP.peer'))`.
The gateway must connect to a `NexusPayMSP` peer (a member of every collection). `cryptogen` is for
development only; in production each organisation runs its own Fabric CA, and the gateway's copies of
the organisations' keys come from AWS Secrets Manager or an HSM.

## On AWS

Amazon Managed Blockchain no longer accepts new customers, so the network is self-managed on EKS:
orderers and peers as workloads, YugabyteDB as the state database, the chaincode as a service, and the
gateway images in ECR.
