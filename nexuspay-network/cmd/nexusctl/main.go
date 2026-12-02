// SPDX-License-Identifier: Apache-2.0

// Command nexusctl calls a nexuspay chaincode function as one of the identities in a gateway
// configuration: for the operator's reference data (countries, FXPs, FXP accounts), PSP
// onboarding and checks. Phase 3 adds the reference-data APIs.
//
//	nexusctl -config gateway.json -as NexusPayMSP Configure
//	nexusctl -config gateway.json -as NexusPayMSP PutCountry @seed/country-de.json
//	nexusctl -config gateway.json -as SourceIPSMSP -query GetPayment 3f2b1c9e-…
//
// An argument starting with @ is read from that file.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/chaincode/api"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/gateway/core"
	"github.com/teamnexuspay/nexuspay-gateway/nexuspay-network/gateway/fabric"
)

func main() {
	cfgPath := flag.String("config", "gateway.json", "gateway configuration (identities and peer)")
	as := flag.String("as", "", "MSP ID whose identity signs")
	query := flag.Bool("query", false, "evaluate instead of submit")
	flag.Parse()
	if *as == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: nexusctl -config FILE -as MSP [-query] FUNCTION [ARG|@FILE ...]")
		os.Exit(2)
	}
	fn, args := flag.Arg(0), flag.Args()[1:]
	write, ok := api.Functions[fn]
	if !ok {
		fail(fmt.Errorf("unknown function %s", fn))
	}
	if *query && write {
		fail(fmt.Errorf("%s changes the ledger: drop -query", fn))
	}
	for i, a := range args {
		if strings.HasPrefix(a, "@") {
			b, err := os.ReadFile(a[1:])
			if err != nil {
				fail(err)
			}
			args[i] = string(b)
		}
	}
	cfg, err := core.LoadConfig(*cfgPath)
	if err != nil {
		fail(err)
	}
	l, err := fabric.Open(cfg)
	if err != nil {
		fail(err)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var out []byte
	if write {
		out, err = l.Submit(ctx, *as, fn, args, nil)
	} else {
		out, err = l.Evaluate(ctx, *as, fn, args...)
	}
	if err != nil {
		fail(err)
	}
	fmt.Println(string(out))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "nexusctl:", err)
	os.Exit(1)
}
