// SPDX-License-Identifier: Apache-2.0

// Command destination-gateway runs a NexusPay gateway with the Destination module only (payments in,
// status reports, the 60-second timer). See also
// cmd/gateway and cmd/source-gateway.
package main

import "github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/gateway/run"

func main() { run.Main(run.Destination) }
