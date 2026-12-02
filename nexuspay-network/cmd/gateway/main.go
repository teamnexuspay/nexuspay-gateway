// SPDX-License-Identifier: Apache-2.0

// Command gateway runs a NexusPay gateway with both modules (Source and Destination). The
// cmd/source-gateway and cmd/destination-gateway commands run one module each.
package main

import "github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/gateway/run"

func main() { run.Main(run.Source | run.Destination) }
