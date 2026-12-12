// Command osinfo prints a few kernel facts and the writable networking
// knobs under net.inet.tcp, using go-freebsd-sysctl.
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/zombocoder/go-freebsd-sysctl"
)

func main() {
	ctx := context.Background()
	c, err := sysctl.New()
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	release, err := c.GetString(ctx, "kern.osrelease")
	if err != nil {
		log.Fatal(err)
	}
	ncpu, err := c.GetInt(ctx, "hw.ncpu")
	if err != nil {
		log.Fatal(err)
	}
	mem, err := c.GetUint(ctx, "hw.physmem")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("FreeBSD %s, %d CPUs, %d MiB RAM\n", release, ncpu, mem>>20)

	nodes, err := c.List(ctx, "net.inet.tcp")
	if err != nil {
		log.Fatal(err)
	}
	for _, md := range nodes {
		if !md.Writable() || !md.Kind.IsInteger() {
			continue
		}
		v, err := c.GetMIB(ctx, md.MIB)
		if err != nil {
			continue
		}
		fmt.Printf("%-45s %-6s %s\n", md.Name, md.Kind, v)
	}
}
