package main

import (
	"context"
	"fmt"
	"time"

	"nvrserver/internal/netscan"
)

func main() {
	start := time.Now()
	res, err := netscan.Discover(context.Background(), 4*time.Second)
	fmt.Printf("elapsed=%v err=%v probes=%d devices=%d\n", time.Since(start).Round(time.Millisecond), err, res.Probes, len(res.Devices))
	for _, d := range res.Interfaces {
		fmt.Printf("  iface %-32s %-16s replies=%d err=%s\n", d.Name, d.IP, d.Replies, d.Error)
	}
	for _, f := range res.Devices {
		fmt.Printf("  DEV %-16s %-10s %-12s %s\n", f.IP, f.Brand, f.Model, f.XAddr)
	}
}