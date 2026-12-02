// SPDX-License-Identifier: Apache-2.0

// Command source-gateway runs a NexusPay gateway with the Source module only (IPS payments out,
// quotes, FXP rates and notifications). See also
// cmd/gateway and cmd/destination-gateway.
package main

import "github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/gateway/run"

func main() { run.Main(run.Source) }
