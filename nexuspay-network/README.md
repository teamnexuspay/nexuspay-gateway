# nexuspay-network: NexusPay ledger, chaincode and gateways

**The NexusPay hub, built on Drunix (NPCI's Hyperledger Fabric fork).** It holds the `nexuspay` chaincode that carries every Nexus rule, and the **Source and Destination Gateways** that the IPS operators and FX Providers connect to. It also holds the Fabric network configuration the hub and the participants run on.

> Receives a payment from the Source IPS, checks it against the quote, the fees and the scheme rules, converts it, and hands it to the Destination IPS. Then it brings the answer back within 60 seconds, or cancels.

Part of the **NexusPay** proof of concept: a multilateral instant cross-border payment scheme that implements the BIS Innovation Hub **Project Nexus** specification on **Hyperledger Fabric**. Drunix's own code in this repository is unchanged; everything NexusPay-specific is in this folder.

**Status:** all five phases implemented (payments, lookups, pricing and reference data, investigations, operations) · **Owner:** NexusPay Technical Operator · **Contact:** teamnexuspay@gmail.com

---

## 1. Where this repo fits

| Repo | Participant | Connects to this hub through |
|---|---|---|
| [`nexuspay-gateway`](https://github.com/teamnexuspay/nexuspay-gateway) (`nexuspay-network/`) | NexusPay hub: chaincode, gateways, network **← this folder** | n/a |
| [`source-ips-operator`](https://github.com/teamnexuspay/source-ips-operator) | Source IPS Operator | Source Gateway (M2), as Fabric org `SourceIPSMSP` |
| [`destination-ips-operator`](https://github.com/teamnexuspay/destination-ips-operator) | Destination IPS Operator | Destination Gateway (M4), as Fabric org `DestinationIPSMSP` |
| [`fxp`](https://github.com/teamnexuspay/fxp) | FX Provider | FXP APIs (M8) and its own callback endpoint (M9), as `FXPMSP` |
| [`source-sap`](https://github.com/teamnexuspay/source-sap) | Source Settlement Access Provider | Its own Fabric org `SourceSAPMSP` (holds the FXP's source-currency account) |
| [`destination-sap`](https://github.com/teamnexuspay/destination-sap) | Destination Settlement Access Provider | Its own Fabric org `DestinationSAPMSP` (holds the FXP's destination-currency account) |
| [`source-psp`](https://github.com/teamnexuspay/source-psp) | Source PSP | Through the Source IPS (identity issued under it) |
| [`destination-psp`](https://github.com/teamnexuspay/destination-psp) | Destination PSP | Through the Destination IPS |

Every gateway deployment plays **both roles**: it is the Source Gateway for payments its IPS sends and the Destination Gateway for payments its IPS receives. The two roles are separate Go modules, so each can also be deployed on its own (section 2.2).

## 2. What it does

### 2.1 The 13-step payment through the hub

The worked example used throughout (the spec's): a Sender in Germany pays €100 to a Recipient in Singapore. The Source PSP keeps a €1.50 fee and settles €98.50. The FXP's rate is 1.37740000, so the hub converts to S$135.67. The Destination PSP's fee is S$0.67, so S$135.00 is credited.

```mermaid
sequenceDiagram
    participant SI as Source IPS
    participant SG as Source Gateway
    participant L as nexuspay chaincode (Drunix)
    participant DG as Destination Gateway
    participant DI as Destination IPS
    participant FX as FXP
    SI->>SG: POST /v1/iso20022/pacs008 (M2)
    SG->>SG: XSD check (400 if invalid)
    SG->>L: SubmitPayment (signed as SourceIPSMSP, XML in transient data)
    L->>L: rules, quote, fees, 60 s deadline, transformation
    SG-->>SI: 202 Accepted
    L-->>DG: event: pacs.008 for DestinationIPSMSP
    DG->>DI: POST /iso20022/pacs008 (M4)
    DI->>DG: POST /v1/iso20022/pacs002 (ACCC)
    DG->>L: RecordStatus (signed as DestinationIPSMSP)
    L-->>SG: event: pacs.002 for SourceIPSMSP
    SG->>SI: POST /iso20022/pacs002 (ACCC)
    L-->>SG: event: FXP notification
    SG->>FX: POST /v1/nexus/payment-notifications (HMAC-signed)
```

If the Destination IPS does not answer a **HIGH** priority payment within its window (60 s from the Source PSP's acceptance time), the destination module's timer runs `ExpireDue`. The Destination IPS then gets a `camt.056` (reason `DS24`) and the Source IPS gets a `pacs.002 RJCT` (reason `AB05`), so both sides end with the same outcome. A **NORM** payment may be answered `PDNG`; one that runs past its window is flagged overdue, and the investigation in section 2.5 takes over.
### 2.2 Architecture and modularity

```mermaid
flowchart LR
  SIPS[Source IPS] -- "M2 pacs.008, acmt.023, quotes" --> SRC
  FXP[FX Provider] -- "M8 rates, tiers, relationships" --> SRC
  subgraph GW["NexusPay gateway (Go, stateless)"]
    SRC[gateway/source]
    DST[gateway/destination]
    CORE[gateway/core]
  end
  SRC -- "submit / evaluate" --> CC
  DST -- "submit / evaluate, ExpireDue every 1 s" --> CC
  CC[("nexuspay chaincode on Drunix peers, YugabyteDB state")] -- "chaincode events" --> SRC
  CC -- "chaincode events" --> DST
  DST -- "M4 pacs.008, camt.056, acmt.023" --> DIPS[Destination IPS]
  DIPS -- "M4 pacs.002, acmt.024" --> DST
  SRC -- "M2 pacs.002, acmt.024, admi.002" --> SIPS
  SRC -- "M9 PAYMENT_COMPLETED" --> FXP
```

| Part | Package | What it holds |
|---|---|---|
| Chaincode rules | `chaincode/model` | Every Nexus rule, independent of Fabric; tested on an in-memory store |
| Chaincode dispatch | `chaincode/api` | Function name + string arguments → `model`; used by the peers and by the gateways' in-memory test ledger |
| Fabric adapter | `chaincode/contract`, `cmd/chaincode` | `contractapi` contract, chaincode-as-a-service launcher |
| ISO 20022 | `nexus/xsd`, `nexus/iso` | XSD validation in Go, message views, the transformations, builders for every message the hub sends |
| Money and IDs | `nexus/money`, `nexus/ids` | Decimal arithmetic (ROUND_HALF_UP, ISO minor units), fee formula, Nexus Message IDs, UUIDs |
| Gateway core | `gateway/core` | Config, mTLS caller identity, delivery with retries, FXP callback signing, event follower, shared endpoints, in-memory ledger |
| Source module | `gateway/source` | Endpoints the Source IPS and the FXPs call; delivers `role=source` messages |
| Destination module | `gateway/destination` | Endpoints the Destination IPS calls; delivers `role=destination` messages; runs the timer |
| Fabric ledger | `gateway/fabric` | `core.Ledger` over the Fabric Gateway client, one signing identity per served organisation |

The gateways hold **no database and no business rule**. Payments, quotes, lookups and timers all live on the ledger. The source and destination modules share only `gateway/core` and meet only on the ledger, so you can deploy them in three ways:

| Binary | Runs |
|---|---|
| `cmd/gateway` | Both modules in one process (simplest) |
| `cmd/source-gateway` | Source module only |
| `cmd/destination-gateway` | Destination module only (with the timer when `hub` is configured) |
| `cmd/nexusctl` | Admin CLI: calls any chaincode function as one of the configured identities |

**Participants' databases are their own business.** The contract between the hub and each participant is the set of ISO 20022 messages and JSON APIs below. The hub never reads or writes a participant's database. YugabyteDB here is Drunix's **ledger state database** (Drunix's SQL state DB support), not a gateway database.

### 2.3 Proxy and account resolution (acmt.023 / acmt.024)

Before the Sender approves, the Source PSP resolves the Recipient through its IPS. A proxy (such as a mobile number) goes to the destination country's proxy directory. When the Recipient's PSP verifies accounts, the account the directory returns is then sent to that PSP for verification. The answer comes back as one acmt.024.

```mermaid
sequenceDiagram
    participant SI as Source IPS
    participant SG as Source Gateway
    participant L as nexuspay chaincode
    participant DG as Destination Gateway
    participant DI as Destination IPS (directory / PSPs)
    SI->>SG: POST /v1/iso20022/acmt023
    SG->>L: SubmitLookup
    L-->>DG: event: acmt.023 (Assignee = proxy directory)
    DG->>DI: POST /iso20022/acmt023
    DI->>DG: POST /v1/iso20022/acmt024 (resolved account)
    DG->>L: RecordLookupReport
    alt Destination PSP verifies accounts
        L-->>DG: event: acmt.023 (Assignee = Destination PSP, account instead of proxy)
        DG->>DI: POST /iso20022/acmt023
        DI->>DG: POST /v1/iso20022/acmt024 (verified name)
        DG->>L: RecordLookupReport
    end
    L-->>SG: event: acmt.024 for the Source IPS
    SG->>SI: POST /iso20022/acmt024
```

### 2.4 Pricing: rates, tiers, relationships and own FX

An FXP publishes a **base rate** per corridor, keyed by its intermediary-agent (IA) accounts at the two SAPs. It can add **tier improvements**: basis points for payments at or above a source-currency threshold. The operator creates **FXP–PSP relationships**; an FXP quotes only to PSPs it has one with, and can set a **PSP improvement** on each. A quote applies the highest tier the amount reaches plus the PSP improvement. For example, 5 bps + 3 bps on 1.37740000 gives 1.37850192.

A Source PSP that holds destination currency at a Destination SAP can be **its own FXP**. It sends a pacs.008 with no `QtId`, its own rate, itself as `IntrmyAgt1`, and the registered SAP account as `IntrmyAgt2`. It gets the amounts it must show the Sender from `GET /v1/fees-and-amounts`.

### 2.5 Investigations, cancellations and returns

The hub chases every payment that has no final status (spec 11.4.4). It sends a `pacs.028` to the Destination IPS 4 minutes after receipt and again every 6 hours, up to 30 hours. It opens a Service Desk ticket after 1 hour of silence, or if the payment is still `PDNG` after 24 hours. The Source IPS can ask at any time with its own `pacs.028`, and the chaincode answers from the ledger. A `camt.056` sent on a HIGH timeout is answered with a `camt.029`; a refusal (`RJCR`) opens a ticket. A **return** is a new pacs.008 the other way, flagged `LclInstrm/Cd = RTR`, that references `NexusOrgnlUETR:<uetr>` in the remittance information. It is linked to the original on the ledger.

```mermaid
sequenceDiagram
    participant SI as Source IPS
    participant SG as Source Gateway
    participant L as nexuspay chaincode
    participant DG as Destination Gateway
    participant DI as Destination IPS
    SI->>SG: POST /v1/iso20022/pacs028 (where is my payment?)
    SG->>L: RequestStatus
    L-->>SG: event: pacs.002 with the ledger status (PDNG while open)
    SG->>SI: POST /iso20022/pacs002
    Note over L: ExpireDue: 4 min after receipt, no final status
    L-->>DG: event: pacs.028 for the Destination IPS
    DG->>DI: POST /iso20022/pacs028
    DI->>DG: POST /v1/iso20022/pacs002 (final status)
    DG->>L: RecordStatus (investigation ends)
    Note over L: 1 h silence or 24 h PDNG: Service Desk ticket (event, ledger, log)
```

### 2.6 Operations and reconciliation

Every IPS and FXP reconciles against the same committed ledger:
- After each Nexus Day ends (00:00 at UTC+08:00, plus 5 minutes), the destination module's timer closes the day. It builds one **camt.054** per IPS and one **FXP transaction report** per FXP, and keeps them in each participant's private collection.
- Participants fetch a manifest with a short-lived, signed download link.
- During the day they use the **operational data feed**, **track and trace** (by UETR), the **FXP summary** and **FXP track and trace**.
- Cases go to the Service Desk through **service requests**.

## 3. Network

### 3.1 Organisations

| Organisation | MSP ID | Who | Nodes |
|---|---|---|---|
| NexusPay orderer | `NexusPayOrdererMSP` | Technical operator | 3 Raft orderers (`orderer0..2.orderer.nexuspay.example`) |
| NexusPay | `NexusPayMSP` | Technical operator (the hub): runs the gateways and timers | `lp0` lite peer (endorses), `cp0` committing peer, `vs0` validation service |
| Source IPS | `SourceIPSMSP` | Source IPS operator; its PSPs are onboarded under it | same split peer |
| Destination IPS | `DestinationIPSMSP` | Destination IPS operator | same |
| FX Provider | `FXPMSP` | Publishes rates, receives notifications | same |
| Source SAP | `SourceSAPMSP` | Holds the FXP's source-currency account | same |
| Destination SAP | `DestinationSAPMSP` | Holds the FXP's destination-currency account | same |

### 3.2 Channel, chaincode and data

| Item | Value |
|---|---|
| Channel | `nexuspay`, all six application organisations (profile `NexusPayChannel` in `configtx/configtx.yaml`) |
| Chaincode | `nexuspay` (Go, this folder), chaincode-as-a-service with Drunix's `ccaas_builder` |
| Endorsement policy | `AND('NexusPayMSP.peer', OR('SourceIPSMSP.peer', 'DestinationIPSMSP.peer', 'FXPMSP.peer'))` |
| Private data | `pdc_SourceIPSMSP`, `pdc_DestinationIPSMSP`, `pdc_FXPMSP` (the FXP's reports) (`collections/collections_config.json`): members are that IPS and `NexusPayMSP`, `memberOnlyRead: true`, `memberOnlyWrite: false` (a source transaction writes into the destination's collection) |
| Block cutting | `BatchTimeout` 500 ms (Drunix sample: 2 s), so ledger writes fit well inside the 60-second window |
| State database | YugabyteDB (Drunix `network.sh -s yugabyte`) |
| Gateway peer | The gateway must connect to a `NexusPayMSP` peer, which is a member of every collection |

**What is public and what is private.** Public state holds no personal data: UETR, status, history with message hashes, amounts, rate, quote ID and agents' institution IDs. Full messages, with names and accounts, are stored only in the private collection of the IPS they belong to. A participant can read a message addressed to it, and only with its own identity.

## 4. Gateway APIs

All calls use **mTLS**. The SHA-256 fingerprint of the client certificate selects the calling organisation (`clientCertSha256` in the config), and that organisation's roles decide what it may call: `source`, `destination` or `fxp`. Errors use the spec's `ErrorApiResponse`: `{"statusCode":"RJCT","reasonCode":"TE001","name":"INVALID_REQUEST","description":"…"}`, with no personal data.

### 4.1 ISO 20022 receiving endpoints

| Endpoint | Module | Caller | Message | Chaincode |
|---|---|---|---|---|
| `POST /v1/iso20022/pacs008` | source | Source IPS | `pacs.008.001.13` (inbound XSD) | `SubmitPayment` |
| `POST /v1/iso20022/acmt023` | source | Source IPS | `acmt.023.001.04` | `SubmitLookup` |
| `POST /v1/iso20022/pacs028` | source | Source IPS | `pacs.028.001.06` | `RequestStatus` (answered with pacs.002) |
| `POST /v1/iso20022/pacs002` | destination | Destination IPS | `pacs.002.001.15` | `RecordStatus` |
| `POST /v1/iso20022/acmt024` | destination | Destination IPS (for its directory and PSPs) | `acmt.024.001.04` | `RecordLookupReport` |
| `POST /v1/iso20022/camt029` | destination | Destination IPS | `camt.029.001.13` | `RecordResolution` |
| `POST /v1/iso20022/admi002` | both | either IPS | `admi.002.001.01`: the IPS rejects a message the hub delivered | logged for operations |

How a submission is answered (spec 11.6.1, 11.8.3):

| Situation | Answer |
|---|---|
| Wrong `Content-Type` | `415` |
| Body over 1 MiB | `413` |
| Fails the Nexus XSD (including DTDs, foreign namespaces, mixed content) | `400` with the XSD error; nothing reaches the ledger |
| Ledger unavailable | `503`: send again (Message IDs are deduplicated) |
| Accepted | `202 {"status":"ACCEPTED_FOR_PROCESSING","reference":"<MsgId>"}` once the transaction is committed. This is not business acceptance. |
| Then fails a technical check | `admi.002` back to the sender (`FF02` usage rule, `AG09` correlation failure) |
| Then a negative business outcome | `pacs.002 RJCT` or a negative `acmt.024` |

### 4.2 Messages the hub delivers

Every delivery is an HTTPS POST to the participant's `endpoint` from the config, with the gateway's client certificate. A delivery is retried on network errors and `5xx` (exponential backoff); a `4xx` is final and logged.

| Message | To | Path on the participant | When |
|---|---|---|---|
| `pacs.008` (destination leg) | Destination IPS | `/iso20022/pacs008` | Payment passed every rule |
| `pacs.002` | Source IPS | `/iso20022/pacs002` | Final status (ACCC, RJCT, BLCK; ACWP shown as ACCC) or a Nexus rejection |
| `pacs.002 ACCC` (leg 5) | Destination IPS | `/iso20022/pacs002` | HIGH payment accepted in time: Nexus confirms to the destination |
| `camt.056` (DS24) | Destination IPS | `/iso20022/camt056` | HIGH payment timed out |
| `acmt.023` (destination leg) | Destination IPS | `/iso20022/acmt023` | Lookup forwarded to the directory or the Destination PSP |
| `acmt.024` | Source IPS | `/iso20022/acmt024` | Lookup answered (or negative from the hub) |
| `pacs.028` | Destination IPS | `/iso20022/pacs028` | Investigation: 4 min after receipt, then every 6 h up to 30 h |
| `pacs.002` (status) | Source IPS | `/iso20022/pacs002` | Answer to its pacs.028: ACCC, RJCT, BLCK or PDNG |
| `admi.002` | the sender | `/iso20022/admi002` | Technical rejection |
| `PAYMENT_COMPLETED` (JSON) | FXP | `/v1/nexus/payment-notifications` | A payment that used its quote was accepted |

The FXP notification (spec 11.11) is signed with **HMAC-SHA256** per RFC 9421: `Signature-Input` covers `@method @authority @path @query content-type content-digest`, with `alg="hmac-sha256"`, `tag="nexus-v1"` and `expires = created + 300`. `Content-Digest` is `sha-512=:…:` (RFC 9530). The body is `eventType`, `eventTime`, `uetr`, `completedAt`, `source{currency,amount,pspId}`, `destination{…}`, `exchangeRate` and `fxpRateId`. The secret comes from an environment variable named in the config. Events are read with a file checkpoint, so delivery is **at-least-once** across restarts, and receivers deduplicate by Message ID (or by `eventType`+`uetr` for the FXP).

### 4.3 JSON APIs

| Endpoint | Module | Caller | Returns |
|---|---|---|---|
| `GET /v1/countries`, `GET /v1/countries/{code}` | both | participants | `countryCode`, `name`, `currencies[]` (`currencyCode`, `decimalPlaces`, `maxAmount`, `minAmount`), `requiredMessageElements`, `supportedInstructionPriorities`, `sla` (timeouts in s) |
| `GET /v1/countries/{code}/address-types-and-inputs` | both | IPSs | Address types with inputs (regex, placeholder, `iso20022XPath` for acmt.023 and pacs.008) |
| `GET /v1/fin-insts[/{role}]` | both | participants | `{finInsts[], nextCursor}`, role `psp`/`fxp`/`sap`/`any`, ordered by country then name, 20 per page |
| `GET /v1/fin-insts/any/{BICFI\|LEI\|otherId}/{id}` | both | participants | One institution; `BE019` unsupported type, `BE020` not found |
| `GET /v1/countries/{code}/fin-insts/{role}` | both | participants | Plain array, for a Destination PSP drop-down |
| `GET /v1/quotes?sourceCountry&sourceCurrency&destinationCountry&destinationCurrency&amountCurrency&amount&finInstIdType&finInstId` | source | Source IPS (for its PSP) | `quoteRequestId` and one quote per eligible FXP: `quoteId`, `issuedDateTime`, `expiryDateTime` (+600 s), `fxpFinInstId`, `exchangeRate`, `debtorAgent`, `intermediaryAgent1/2(+Account)`, `creditorAgent{interbankSettlementAmount, chargesAmount, creditorAccountAmount}` |
| `GET /v1/fee-formulas/destination-agent-fee/{country}/{currency}` | source | Source IPS | `countryCode`, `nominalFee{amount,currency}`, `percentageFee`, `validTo` (next 23:59:59+08:00) |
| `GET /v1/fees-and-amounts/{src}/{srcCcy}/{dst}/{dstCcy}/{amtCcy}/{amount}/{rate}?finInstIdType&finInstId` | source | Source IPS (PSP doing its own FX) | `debtorAgent`, `creditorAgent` amounts for the PSP's rate; stateless, no quote ID |
| `GET /v1/connectivity/heartbeat` | both | anyone | `200 UP` when the ledger answers, `503 DEGRADED` otherwise |

Reference data responses carry an `ETag` and `Cache-Control: max-age=300`, and answer `304` to a matching `If-None-Match`.

### 4.4 FXP APIs (spec 11.10)

Each call runs as the calling FXP's own organisation, so an FXP only sees and changes its own data.

| Endpoint | Purpose |
|---|---|
| `POST /v1/rates` | `{sourceIAAccount, destinationIAAccount, rate}`: IA accounts as `{addressTypeCode: IBAN\|ACCT, fields: {iban \| accountNumber[, finInstId]}}`, resolved against the FXP's registered accounts (the corridor form `{sourceCountry, …, rate}` is also accepted). Supersedes the live rate for the pair |
| `GET /v1/rates` | Live rates, or `includeExpired=true` (needs `limit`) for 13 months of history; filters `sourceCurrency`, `destinationCurrency`, `sourceIps`, `destinationIps`; `limit` ≤ 100, `cursor`; returns `{items, nextCursor}` |
| `GET /v1/rates/count` | `{count}` |
| `DELETE /v1/rates/{id}` | Withdraw a live rate; issued quotes are honoured for their 600 s |
| `POST /v1/tiers` | `{sourceCurrency, threshold, improvementBps}`: replaces the tier with the same currency and threshold |
| `GET /v1/tiers`, `/v1/tiers/count`, `GET /v1/tiers/{id}`, `DELETE /v1/tiers/{id}` | List, count, read, withdraw |
| `GET /v1/relationships/fxps/{fxpId}/psps[/{pspId}]` | The FXP's relationships (created by the operator) |
| `PUT /v1/relationships/fxps/{fxpId}/psps/{pspId}` | `{pspImprovementBps}` (0 removes the improvement) |

Responses use the spec's shapes: `RateResponse` (`id`, `fxpId`, `sourceIAAccount`, `destinationIAAccount`, `sourceCurrency`, `destinationCurrency`, `sourceIps`, `destinationIps`, `rate`, `createdDateTime`, `isExpired`, `expiryDateTime`), `TierResponse`, and the relationship record.

### 4.5 Operation APIs (spec 11.9, 11.12)

Responses carry `Cache-Control: no-store`; data is read from the ledger as the caller, so a participant sees only its own payments. Nexus Day = UTC+08:00.

| Endpoint | Caller | Returns |
|---|---|---|
| `GET /v1/operational-transactions?fromDate&toDate[&direction&status&statusSource&pspId&sendingIpso&receivingIpso&pendingAgeBucket&pageSize]` | IPS | `TransactionPage`: `authoritative:false`, `items`, `returnedCount`, `dataAsOf`, `evaluatedAt`, `dataQuality`, `nextCursor` (continuation sends only `cursor`, signed, 15 min), `cursorExpiresAt`. At most 31 days; `pageSize` 1–2,500. Each item: status, statusSource (`NEXUS`/`DESTINATION`), times, rejection or pending reason and age, entry/destination amounts, credit/debit, direction, bank transaction code (`PMNT`/`IRCT` or `RRCT`/`XBCT`), references, the two charges (`SPSP`, `DPSP`), agents; no names, addresses, proxies or remittance data |
| `GET /v1/track-and-trace/{uetr}` | IPS | `TrackAndTraceResult`: status as Nexus sees it (`ACCC`, `RJCT`, `PDNG`, `BLCK`; never ACWP), statusSource, acceptedAt, updatedAt, finalStatusAt, rejectionReason, pendingReason (`AWAITING_DESTINATION_RESPONSE`, `UNDER_INVESTIGATION`, `DESTINATION_PROCESSING` + destinationReasonCode). `404 BE904` for absent and not entitled alike |
| `GET /v1/camt054?date=YYYYMMDD` | IPS | Manifest: `manifestVersion`, `reportType CAMT054`, participant, `nexusDay`, `closeVersion` (highest), period, `totals` per status, `files[]` with `SHA512` and `SHA256` checksums and a `url` valid 300 s. `409 BE902` (with `Retry-After`) before the day is closed, `404 BE901` if none |
| `GET /v1/fxp-transaction-report?date=YYYYMMDD` | FXP | The same for the FXP (`FXPTXN`, completed payments only, `totals.ACCC`) |
| `GET /v1/reports/download/{name}?expires&sig` | the report's participant | The camt.054 XML (link signed with the gateway's report secret, bound to the participant) |
| `GET /v1/fxp-transaction-summary?fromDate&toDate` | FXP | `corridors[]` (count, total source and destination amounts) and `currencies[]` (`amountReceived`, `amountPaidOut`, `netAmount`) for completed payments |
| `GET /v1/fxp-track-and-trace/{uetr}` | FXP | A completed payment priced with its rates, fields as in `PAYMENT_COMPLETED` (recovers a missed callback); `404 BE904` otherwise |
| `POST /v1/service-requests` | IPS, FXP | `Idempotency-Key` (UUID v4) required, JSON ≤ 64 KiB, optional `Content-Digest`. Category and request code from the spec's catalogue, recipient `NGO`/`NGP`/`IPSO`/`FXP` (FXPs: NGO or NGP only), `subject` ≤ 200, `description` ≤ 10,000, payload rules (`uetr` for recalls and information requests). `202 {requestId, status: ACCEPTED, acceptedAt}`; a replay returns the same receipt; same key, other content: `409 BE912` |

## 5. Chaincode `nexuspay`

### 5.1 Functions

| Function | Caller | What it does |
|---|---|---|
| `Configure` | operator, once | Records the hub organisation |
| `PutCountry` | hub | Country reference data: currencies, IPS MSP and BIC, clearing system code, gateway BIC, min/max amounts, HIGH support, timeouts, destination fee formulas, `proxyTypes`, `proxyDirectoryAgent`, `requiredMessageElements` (one IPS per country) |
| `PutFXP`, `PutFXPAccount` | hub | Register an FXP and its accounts at the SAPs (the intermediary agents a pacs.008 must name) |
| `PutPSP` | hub or the country's IPS | Onboard a PSP (only active PSPs can send or receive); `accountResolution` if it answers acmt.023 |
| `PublishRate`, `WithdrawRate` | FXP | Base rate per corridor (exactly 8 decimals); history is kept, a withdrawal is a new state |
| `CreateQuotes` | source IPS | One quote per eligible FXP, valid 600 s against block time, capped to both countries' maximums, only for FXPs with a relationship, with tier and PSP improvements |
| `SubmitPayment` | source IPS | The source pacs.008 (transient field `pacs008`): section 5.2 |
| `RecordStatus` | destination IPS | The destination pacs.002 (transient field `pacs002`): first response wins; PDNG only for NORM; ACWP shown to the source as ACCC; FctvIntrBkSttlmDt required for ACCC/ACWP and absent for RJCT |
| `ExpireDue` | hub (destination gateway, every second) | Payments past their window: HIGH → camt.056 DS24 + RJCT AB05; NORM → overdue; lookups → negative acmt.024 NORR |
| `SubmitLookup` | source IPS | The acmt.023 (transient field `acmt023`): section 5.4 |
| `RecordLookupReport` | destination IPS | The acmt.024 (transient field `acmt024`): section 5.4 |
| `PutTier`, `WithdrawTier`, `GetTier`, `ListTiers` | FXP | Tier improvements |
| `PutRelationship`, `EndRelationship` | hub | FXP–PSP relationships |
| `SetPSPImprovement`, `GetRelationship`, `ListRelationships` | FXP | PSP improvement and reads |
| `ListRates`, `WithdrawRateByID` | FXP | Rate history and withdrawal by ID |
| `PutAddressTypes`, `GetAddressTypes` | country's IPS or hub / anyone | Address types and inputs |
| `PutSAP`, `ListInstitutions` | hub / anyone | SAP registry; the PSP, FXP and SAP directory |
| `PutOwnFXAccount` | source country's IPS or hub | A Source PSP's account at a Destination SAP for its own FX |
| `FeesAndAmounts` | source IPS | Amounts for a PSP's own rate (read-only) |
| `RequestStatus` | source IPS | The pacs.028 (transient field `pacs028`): section 5.5 |
| `RecordResolution` | destination IPS | The camt.029 (transient field `camt029`): section 5.5 |
| `GetReturnTrace`, `ListTickets` | parties / hub and the ticket's IPS | A payment with its original or returns; Service Desk tickets |
| `ListTransactions` | parties | The caller's payments for a range of Nexus Days (≤ 31) |
| `CloseDay`, `ReportParticipants` | hub | Build one participant's report for a closed Nexus Day (section 5.6); the IPSs and FXPs to report to |
| `GetManifest`, `GetReportFile` | the report's participant (or hub) | Manifest; the file from the caller's own collection |
| `SubmitServiceRequest` | IPS, FXP | Idempotent Service Desk request |
| `GetCountry`, `ListCountries`, `GetQuote`, `GetFeeFormula`, `GetPayment`, `GetLookup`, `GetOutbound` | parties | Reads; `GetOutbound` returns a message from the caller's own collection |

### 5.2 Payment rules, in order

**Technical (admi.002 FF02 to the Source IPS):**
- `GrpHdr/MsgId`: today's or yesterday's UTC date, type `PS08`, and the sending IPS's BIC-11 as sender.
- `SttlmInf/ClrSys/Cd` must be the sending IPS's clearing system.
- `PreAgrdXchgRate` has exactly 8 decimals.
- `UETR` is a lowercase UUID v4.
- `AccptncDtTm` is a UTC timestamp.

**Business (pacs.002 RJCT to the Source IPS; the UETR is recorded so it cannot be replayed):**

| Order | Code | Check |
|---|---|---|
| 1 | `DUPL` | Message ID (per sender) or UETR already used |
| 2 | `BE19` | `ChrgBr` is not `DEBT` |
| 3 | `CURR` | Settlement currency not the source country's; `UnitCcy`/`QtdCcy` not the quote's |
| 4 | own FX: `RC11`, `AGNT` | No `QtId`: the Source PSP is its own FXP. `IntrmyAgt1` must be itself (with its account), `IntrmyAgt2`/`Acct` a registered own-FX account (else `RC11`), and any `FXAgt` itself (else `AGNT`); its rate is applied as given |
| 5 | `FF02` | Unknown quote, or a quote for another source country |
| 6 | `DS04` | Quote expired (600 s, against block time) |
| 7 | `AM09` | Rate or source settlement amount differs from the quote |
| 8 | `AGNT` | `FXAgt` is not the quote's FXP |
| 9 | `RC11` | `IntrmyAgt1/2` or their accounts are not the quote's |
| 10 | `AM02` | Outside a source or destination minimum or maximum |
| 11 | `AM09` | Destination PSP fee differs from the formula on the ledger |
| 12 | `DNOR` / `CNOR` | Debtor / creditor agent not an active onboarded PSP |
| 13 | `AG02` | HIGH priority into a country without HIGH support |
| 14 | `AB06` | Window already passed on arrival |

**Then the transformation** (a chaincode function, spec 11.6.2) builds the destination-leg pacs.008:
- New Message ID (`…NXPS081…` from the destination gateway BIC) and `CreDtTm`.
- The destination clearing system.
- `IntrBkSttlmAmt` converted at the quoted rate (ROUND_HALF_UP to the currency's minor units).
- `AgrdRate` completed with `QtId` and `FXAgt`.
- `IntrmyAgt1(+Acct)` moved to `PrvsInstgAgt1`, and `IntrmyAgt2(+Acct)` kept.
- `InstgAgt` set to the Destination SAP and `InstdAgt` to the creditor agent.
- Elements the outbound profile does not allow are removed, children are put in schema order, and the result is validated against the outbound XSD.

A correlated `pacs.002` that breaks a usage rule (for example PDNG on HIGH) gets `admi.002 FF02` to the Destination IPS, and also `pacs.002 RJCT DS28` to the Source IPS (spec 11.6.1). A pacs.002 that matches no open payment gets `admi.002 AG09`.

### 5.3 The 60-second window

| Item | Rule |
|---|---|
| Deadline | `AccptncDtTm` + the destination country's timeout (`highPriorityTimeoutSeconds` / `normalPriorityTimeoutSeconds`, default 60) |
| Clock | Transaction timestamp: every endorser decides the same |
| Index | `deadline~<ms>~<uetr>`, walked in order by `ExpireDue` (batches of 50, every `timerInterval`) |
| HIGH, no answer | `camt.056` DS24 → Destination IPS, `pacs.002 RJCT AB05` → Source IPS, status `TIMED_OUT` |
| HIGH, late acceptance | Treated as timed out (the late ACCC does not count) |
| HIGH, in time | `pacs.002 ACCC` to the source, leg-5 `pacs.002 ACCC` to the destination |
| NORM | `PDNG` allowed and recorded (not forwarded); past the window → `overdue` flag and event; the investigation (section 5.5) runs until a final status |
| Several timers | Concurrent `ExpireDue` calls on the same payment conflict at commit; only one takes effect |

### 5.4 Lookup rules

**Technical (admi.002 FF02 to the Source IPS):**
- `Assgnmt/MsgId`: type `AC23`, today or yesterday, IPS sender, not reused.
- `Vrfctn/Id` is YYYYMMDD + the IPS BIC-11 + the PSP BIC-11 + 5 characters.
- The destination country is set in `Vrfctn/PtyAndAcctId/Agt/FinInstnId/PstlAdr/Ctry`.
- No `Pty/Nm` (name comparison is not supported).
- A non-IBAN account needs an institution.

**Negative acmt.024 to the Source IPS:**

| Code | When |
|---|---|
| `DUPL` | Verification ID already used: the original answer stands, no new lookup |
| `RC03` | Source PSP not an active onboarded PSP |
| `AGNT` | Unknown destination country, or the source country itself |
| `FF01` | Proxy type not accepted by the destination (its address types, else `proxyTypes`) |
| `RC04` / `BNOR` | Destination PSP unknown / not active |
| `AB08` | Account lookup at a PSP that does not verify accounts |
| `NORR` | Nobody answered within the destination's window |
| `DS28` | The destination's acmt.024 broke a usage rule (it also gets admi.002 FF02) |

**Routing (only the assignment changes, spec 11.6.3):**
- The destination-leg acmt.023 has a new Message ID from the destination gateway. The Source PSP is kept as `FrstAgt`, the gateway becomes `Assgnr`, and the `Assgne` is the directory (`proxyDirectoryAgent`, default the IPS) or the PSP, with the requesting country.
- For account verification after a proxy is resolved, the resolved account and PSP replace the proxy.
- The acmt.024 to the source keeps the report unchanged; only `Assgnr` (gateway) and `Assgne` (Source PSP) change.
- **Names are never masked or changed by the hub.** The real name in `Pty/Nm` goes to the Source PSP for screening. Masking the display name in `Acct/Nm` is up to the directory or PSP that supplies it. *Note:* the contract sample `acmt.024.001.04_outbound.xml` shows a masked `Pty/Nm`; the code follows the spec text (11.2.3 step 4).
- The ledger keeps only the outcome and a SHA-256 of the resolved PSP and account.

### 5.5 Investigations, cancellations and returns

| Rule | Value |
|---|---|
| First `pacs.028` to the Destination IPS | 4 minutes after receipt with no final status (`ACCC`, `RJCT`, `BLCK`) |
| Repeats | Every 6 hours, up to 30 hours (5 in all); each is recorded in the payment history (`STATUS_REQUESTED`) |
| Ticket `NO_RESPONSE` | Still no pacs.002 at all after 1 hour |
| Ticket `STILL_PENDING` | Still `PDNG` after 24 hours |
| Tickets | In the `nexuspay` event (`tickets[]`), on the ledger (`ticket~<uetr>~<reason>`, `ListTickets`: the hub sees all, an IPS its own), logged by the destination module and passed to an optional `Tickets` hook |
| End | A final status deletes the investigation; the timer index is `invest~<ms>~<uetr>` |
| Source `pacs.028` | `MsgId` type `PS28`, IPS sender, not reused (else admi.002 FF02); the UETR must be one of this IPS's payments (else AG09); answered with a pacs.002 built from the ledger: `ACCC` (with settlement date), `RJCT`/`BLCK` (with reason), `PDNG` while open |
| `camt.029` | `Assgnmt/Id` type `CA29`, IPS sender; must match a TIMED_OUT payment of this IPS with no resolution yet (else AG09); `Sts/Conf` `CNCL` (cancelled), `PDCR` (pending), `RJCR` (refused: ticket `CANCELLATION_REFUSED`) |
| Returns | `LclInstrm/Cd = RTR` and `NexusOrgnlUETR:<uetr>` in `RmtInf/Ustrd` or `Strd/AddtlRmtInf`; linked (`returnOf` / `returns`) when the original was ACCEPTED in the opposite direction, otherwise kept as an unmatched reference; a return is never rejected for its reference. `GetReturnTrace` shows both legs and the FX difference |

The timers read committed state, so `ExpireDue` never investigates a payment it changed earlier in the same transaction; that payment waits for the next run.

### 5.6 Daily reports

| Rule | Value |
|---|---|
| Nexus Day | 00:00:00.000–23:59:59.999 at UTC+08:00; a payment belongs to the day Nexus accepted it (`pday~<YYYYMMDD>~<uetr>`) |
| When | The destination module (with the hub identity) closes the previous day 5 minutes after it ends; one `CloseDay` per IPS and FXP, so each transaction reads only that participant's collection |
| IPS camt.054 | Every payment the IPS sent (DBIT, source amount) or received (CRDT, destination amount), status `ACCC`/`RJCT`/`PDNG`/`BLCK` in `Sts/Prtry`, booking time for ACCC and BLCK, references, instructed and transaction amounts with the exchange rate, both PSP charges, debtor and creditor accounts (from the IPS's own copy of the pacs.008), `RRCT` and `LclInstrm RTR` for returns |
| FXP report | Completed payments priced with its rates: source amount received, rate, both legs' PSPs, its IA accounts at the two SAPs |
| Versions | Closing again publishes a new `closeVersion` only if the content changed (corrections are new versions, never edits) |
| File name | `NEXUS_<CAMT054\|FXPTXN>_<participant BIC>_<YYYYMMDD>_v<closeVersion>_1.xml`, checksums SHA-512 and SHA-256 |
| Not implemented | OpenPGP signing and encryption of the files (served over mTLS instead) |

### 5.7 Keys and events

| Key | Contents |
|---|---|
| `country~<code>`, `fxp~<msp>`, `fxpacct~<fxp>~<country>~<ccy>`, `psp~<country>~<agent>` | Reference data |
| `rate~<fxp>~<corridor>` / `ratehist~<id>` | Live rate / every rate ever published |
| `quote~<id>` | Stored quotes |
| `payment~<uetr>` | Public payment record with history and message hashes |
| `msgid~<sender>~<msgId>` | Replay protection |
| `deadline~<ms>~<uetr>` | Timer index |
| `lookup~<verificationId>`, `ldeadline~<ms>~<id>` | Lookups and their timer index |
| `tier~<fxp>~<ccy>~<threshold>` / `tierhist~<id>`, `rel~<fxp>~<psp>` | Tiers, relationships |
| `addrtypes~<country>`, `sap~<country>~<agent>`, `ownfx~<country>~<psp>~<dstCountry>~<ccy>` | Address types, SAPs, own-FX accounts |
| `invest~<ms>~<uetr>`, `ticket~<uetr>~<reason>` | Investigation timer index, Service Desk tickets |
| `pday~<YYYYMMDD>~<uetr>`, `manifest~<type>~<msp>~<day>`, `svcreq~<msp>~<key>` | Nexus Day index, report manifests, service requests |
| `report~<name>` in `pdc_<participant>` | Report files (private) |
| `msg~<msgId>` in `pdc_<IPS MSP>` | Full ISO 20022 messages (private) |

A transaction emits at most one chaincode event, `nexuspay`. It is JSON with `type` and `txId`, plus:
- `deliveries[]`: `to` (MSP), `role` (`source`/`destination`), `kind` (`pacs.008`, `pacs.002`, `camt.056`, `acmt.023`, `acmt.024`, `pacs.028`, `admi.002`), `key` (Message ID for `GetOutbound`) and `uetr`.
- `notifications[]` for FXPs.
- `overdue[]`: UETRs of NORM payments past their window.
- `tickets[]`: Service Desk tickets (`uetr`, `for`, `reason`, `at`).

## 6. Data contract

- `contracts/xsd/`: the Nexus XSDs (inbound and outbound profiles), the same files as in the participant repos.
- `contracts/samples/`: one sample per message and direction; the tests check the hub's output against them.
- `nexus/xsd` validates in Go from the XSDs compiled by `tools/xsd2json.py` (embedded with `go:embed`). It checks sequences and choices, cardinality, every facet (patterns ANDed per derivation step, lengths, digits, enumerations) and base lexical forms. It refuses DTDs, processing instructions, foreign namespaces and mixed content. It agrees with libxml2 on 19,326 mutated messages (`nexus/xsd/testdata/corpus`).
- Amounts are big rationals; rounding is ROUND_HALF_UP to ISO 4217 minor units; rates have exactly 8 decimals; the fee is the nominal fee + percentage × creditor interbank amount.

## 7. Configuration

`gateway/gateway.example.json`:

| Field | Meaning |
|---|---|
| `listen`, `tls.cert`, `tls.key`, `tls.clientCa` | HTTPS listener; client certificates must chain to `clientCa` |
| `fabric.peer`, `peerTlsCa`, `hostOverride`, `channel`, `chaincode`, `eventsMsp` | Fabric Gateway connection (a `NexusPayMSP` peer); identity used to read events |
| `hub` | The operator identity (`NexusPayMSP`): needed by the destination module's timer and by `nexusctl` |
| `orgs[]` | Served organisations: `msp`, `roles` (`source`, `destination`, `fxp`), `clientCertSha256[]`, `certPath`/`keyPath` (Fabric identity), `endpoint` (base URL of its receiving endpoints), and for an FXP `callbackKeyId` and `callbackSecretEnv` |
| `delivery.cert`, `key`, `ca`, `timeout` (`"10s"`), `attempts` | Client certificate and policy for outgoing deliveries |
| `checkpointDir` | Where event checkpoints are kept (one per module) |
| `reports.baseUrl`, `reports.secretEnv` | Public base URL for report download links; env var with the secret that signs links and feed cursors (the same on every replica) |
| `timerInterval` | How often `ExpireDue` runs (`"1s"`) |

The gateway signs each organisation's transactions with that organisation's key (custodial). On AWS, mount the keys from Secrets Manager or use an HSM. Chaincode: `CHAINCODE_SERVER_ADDRESS`, `CHAINCODE_ID`, `CHAINCODE_TLS_DISABLED`, `CHAINCODE_TLS_KEY`, `CHAINCODE_TLS_CERT`, `CHAINCODE_CLIENT_CA_CERT`.

## 8. Build, test and run

```bash
cd nexuspay-network
go test ./nexus/... ./chaincode/model ./gateway/core ./gateway/e2e   # no network or Fabric needed
go mod tidy          # first build with network access: creates go.sum (commit it)
go build ./...
```

| Test | Covers |
|---|---|
| `nexus/xsd` | Validator vs libxml2 corpus, parser hardening |
| `nexus/iso` | Transformations and builders against the contract samples |
| `nexus/money`, `nexus/ids` | Worked example amounts, rounding, Message IDs |
| `chaincode/model` | Every rule and reject code, the 60-second window, replays, private data placement, lookups, tiers, relationships, own FX, directory, pacs.028 both ways, investigation schedule and tickets, camt.029, returns, Nexus Day listing and visibility, camt.054 and FXP reports with versions, service requests |
| `gateway/e2e` | Both modules over HTTPS with mTLS against the real chaincode logic: worked example end to end, HIGH timeout, refusals, proxy lookup, FXP and reference APIs, ETags, pacs.028 and camt.029, operational feed, track and trace, day close by the timer with download, FXP summary and track and trace, service requests, seed files |

```bash
# Drunix test network with YugabyteDB, chaincode as a service
nexuspay-network/scripts/testnet.sh up
nexuspay-network/scripts/testnet.sh deploy

# Full network material: six organisations, three Raft orderers
make configtxgen cryptogen && export PATH=$PWD/build/bin:$PATH
nexuspay-network/scripts/generate.sh

# Reference data for the worked example (seed/)
nexusctl -config gateway.json -as NexusPayMSP Configure
nexusctl -config gateway.json -as NexusPayMSP PutCountry @seed/country-de.json      # and country-sg.json
nexusctl -config gateway.json -as NexusPayMSP PutFXP @seed/fxp.json
nexusctl -config gateway.json -as NexusPayMSP PutFXPAccount @seed/fxp-account-de.json  # and fxp-account-sg.json
nexusctl -config gateway.json -as SourceIPSMSP PutPSP @seed/psp-de.json
nexusctl -config gateway.json -as DestinationIPSMSP PutPSP @seed/psp-sg.json
nexusctl -config gateway.json -as NexusPayMSP PutRelationship @seed/relationship-fxp-de.json
nexusctl -config gateway.json -as NexusPayMSP PutSAP @seed/sap-de.json                # and sap-sg.json
nexusctl -config gateway.json -as DestinationIPSMSP PutAddressTypes @seed/address-types-sg.json
nexusctl -config gateway.json -as FXPMSP PutTier @seed/tier-eur.json
nexusctl -config gateway.json -as FXPMSP PublishRate @seed/rate-de-sg.json

# The gateway (both modules)
gateway -config gateway.json
```

Images: `Dockerfile` (chaincode as a service; also what `deployCCAAS` builds) and `gateway.Dockerfile` (`--build-arg GATEWAY=gateway|source-gateway|destination-gateway|nexusctl`).

## 9. On AWS

Amazon Managed Blockchain no longer accepts new customers, so the network is self-managed on **EKS**:
- Orderers and each organisation's split peers run as workloads.
- YugabyteDB is the state database.
- The chaincode runs as a service.
- The gateway images are stored in **ECR**.
- Organisation keys are kept in **Secrets Manager** or an HSM.

`cryptogen` is for development only; in production each organisation runs its own Fabric CA.

## 10. Layout

```text
nexuspay-network/
├── nexus/{xsd,iso,money,ids}           # ISO 20022, amounts, identifiers
├── chaincode/{model,api,contract}      # rules, dispatch, Fabric adapter
├── gateway/{core,source,destination,fabric,run,e2e}
├── cmd/{chaincode,gateway,source-gateway,destination-gateway,nexusctl}
├── contracts/{xsd,samples}             # Nexus XSDs and sample messages
├── tools/xsd2json.py                   # compiles the XSDs for nexus/xsd
├── configtx/  organizations/cryptogen/  collections/  seed/
├── Dockerfile  gateway.Dockerfile
└── scripts/{generate.sh,testnet.sh}
```

## 11. Delivery plan

| Phase | Scope | Status |
|---|---|---|
| 1 | Payments: quotes, FX, fees, validation, transformation, 60-second window, status reports, FXP notifications | done |
| 2 | Proxy and account lookups (acmt.023 / acmt.024) | done |
| 3 | Reference data APIs, FXP tiers and PSP relationships, rates by IA account, PSPs' own FX | done |
| 4 | Investigations: pacs.028 status requests, camt.056 / camt.029, returns, overdue NORM payments | done |
| 5 | Operations: camt.054, transaction lists, track and trace, FXP reports, service requests | done |

**Not verified yet.**
- The Fabric-dependent packages (`chaincode/contract`, `gateway/fabric`, `cmd/*`) have been type-checked only against stand-ins for the Fabric libraries; they still need a run on a live Drunix network.
- `go.sum` will be created by the first `go mod tidy` with network access.

## 12. References

- *NexusPay: Overview and Technical Specification* (sections 11.1–11.11), summarising the Nexus Payments Docs (Nexus Global Payments) and the BIS Innovation Hub Project Nexus report.
- Nexus Message Specifications and XSDs: `contracts/`.
- Drunix: the repository root `README.md` and `docs/drunix-arch.md`.
