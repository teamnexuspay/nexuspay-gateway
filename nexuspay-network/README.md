# nexuspay-network: the NexusPay ledger network on Drunix

Configuration for the NexusPay network that runs on Drunix (this repository's Hyperledger Fabric fork,
backwards compatible with Fabric 2.5). Drunix's own code and its `drunix-network/` samples are
not changed; everything NexusPay-specific is in this folder.

## Organisations

| Organisation | MSP ID | Who | Repo | Nodes |
|---|---|---|---|---|
| NexusPay orderer | `NexusPayOrdererMSP` | NexusPay Technical Operator | this repo | 3 Raft orderers |
| NexusPay | `NexusPayMSP` | NexusPay Technical Operator: the hub that receives, checks, converts and routes messages | `nexuspay-hub` | lite peer, committing peer, validation service |
| Source IPS | `SourceIPSMSP` | Source IPS operator (direct participant) | `source-ips-operator` | same |
| Destination IPS | `DestinationIPSMSP` | Destination IPS operator (direct participant) | `destination-ips-operator` | same |
| FX Provider | `FXPMSP` | FX Provider (direct participant) | `fxp` | same |

PSPs and SAPs are indirect participants: they reach NexusPay through their IPS and have no Fabric identity.

Node names follow Drunix's split peer: `lp0` (lite peer, endorses), `cp0` (committing peer,
validates and commits) and `vs0` (stateless validation service), e.g. `lp0.sourceips.example`.

## Channel and chaincode

- **Channel:** `nexuspay`, all four organisations (profile `NexusPayChannel` in `configtx/configtx.yaml`).
- **Chaincode:** `nexuspay`, written in Go, source in `nexuspay-hub/chaincode`. It holds payment states,
  quotes and the 60-second end-to-end rule. On EKS it runs as chaincode-as-a-service (Drunix ships the
  `ccaas_builder`).
- **Endorsement policy (full network):** the operator plus the organisation that submits the step:
  `AND('NexusPayMSP.peer', OR('SourceIPSMSP.peer', 'DestinationIPSMSP.peer', 'FXPMSP.peer'))`.
- **Block cutting:** `BatchTimeout` is 500 ms (Drunix's sample uses 2 s), so ledger writes fit inside the
  60-second window.
- **No personal data on the ledger:** names, accounts and proxies stay in the participants' own
  databases. The ledger keeps the UETR, the payment state and timestamps, the quote ID and rate,
  amounts, and hashes of the ISO 20022 messages.

## Layout

```text
nexuspay-network/
├── configtx/configtx.yaml              # orgs, policies, Raft orderers, NexusPayChannel profile
├── organizations/cryptogen/            # crypto-config-*.yaml for the orderer org and four peer orgs
├── scripts/generate.sh                 # crypto material + nexuspay channel genesis block → build/
├── scripts/testnet.sh                  # phase 1: NexusPay chaincode on Drunix's 2-org test network
└── build/                              # generated, git-ignored (certificates and private keys)
```

## Phase 1: try the chaincode on the Drunix test network

Drunix's test network has two organisations; Org1 stands in for the Source IPS and Org2 for the
Destination IPS. Build the Drunix binaries first (see `drunix-network/test-network/README.md`), clone
`nexuspay-hub` next to this repository, then:

```bash
nexuspay-network/scripts/testnet.sh up       # network + channel "nexuspay"
nexuspay-network/scripts/testnet.sh deploy   # chaincode "nexuspay" from ../nexuspay-hub/chaincode
nexuspay-network/scripts/testnet.sh down
```

## Phase 2: the full NexusPay network

```bash
make configtxgen cryptogen && export PATH=$PWD/build/bin:$PATH
nexuspay-network/scripts/generate.sh         # build/organizations/ and build/channel-artifacts/nexuspay.block
```

This generates the certificates for all five organisations and the `nexuspay` channel genesis block
(checked: four application orgs, three Raft consenters). `cryptogen` is for development only; in
production each organisation runs its own Fabric CA and keeps its keys (on AWS, in Secrets Manager or
an HSM). Running the nodes (Docker Compose locally, Kubernetes manifests for EKS) is the next step.

## On AWS

Amazon Managed Blockchain no longer accepts new customers, so the network is self-managed on EKS:
the orderers and each organisation's peers as Kubernetes workloads, chaincode as a service, and
the Drunix images from this repository's GHCR workflow (or copied to ECR).
