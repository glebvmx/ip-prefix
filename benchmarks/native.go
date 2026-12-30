// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"time"

	"github.com/glebvmx/rattler-ip/oracle"
)

func low(a netip.Addr) uint64 {
	if a.Is4() {
		x := a.As4()
		return uint64(binary.BigEndian.Uint32(x[:]))
	}
	x := a.As16()
	return binary.BigEndian.Uint64(x[8:])
}

func hashPrefix(state uint64, p netip.Prefix) uint64 {
	if p.Addr().Is6() {
		x := p.Addr().As16()
		state = state*65599 ^ binary.BigEndian.Uint64(x[:8])
	}
	state = state*65599 ^ low(p.Addr())
	return state*65599 ^ uint64(p.Bits())
}

//go:noinline
func batch(op string, table, queries []netip.Prefix, text []string, wire []byte, width int) (uint64, []netip.Prefix) {
	var sum uint64
	switch op {
	case "parse":
		for _, s := range text {
			sum += low(netip.MustParseAddr(s))
		}
	case "format":
		for _, p := range table {
			sum += uint64(len(p.Addr().String()))
		}
	case "binary":
		for len(wire) > 0 {
			a, ok := netip.AddrFromSlice(wire[:width])
			if !ok {
				panic("invalid binary address")
			}
			sum += low(a)
			wire = wire[width+1:]
		}
	case "mask":
		for _, p := range table {
			sum += low(p.Masked().Addr())
		}
	case "contains":
		for i := 0; i < len(table); i += 2 {
			if table[i].Contains(table[i+1].Addr()) {
				sum++
			}
		}
	case "overlaps":
		for i := 0; i < len(table); i += 2 {
			if table[i].Overlaps(table[i+1]) {
				sum++
			}
		}
	case "intersection":
		for i := 0; i < len(table); i += 2 {
			if p, ok := oracle.Intersection(table[i], table[i+1]); ok {
				sum += low(p.Addr()) ^ uint64(p.Bits())
			}
		}
	case "aggregate":
		out := oracle.Aggregate(table)
		return uint64(len(out)), out
	case "lpm", "radix":
		for _, q := range queries {
			sum = sum*65599 ^ uint64(oracle.LPM(table, q.Addr())+1)
		}
	default:
		panic("unknown benchmark")
	}
	return sum, nil
}

func goWorker(args []string) {
	width, err := strconv.Atoi(args[1])
	check(err)
	n, err := strconv.Atoi(args[2])
	check(err)
	wire, err := os.ReadFile(args[3])
	check(err)
	data := decode(wire, width)
	table, queries := data[:n], data[n:]
	var text []string
	if args[0] == "parse" {
		for _, p := range table {
			text = append(text, p.Addr().String())
		}
	}

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	result, out := batch(args[0], table, queries, text, wire, width)
	elapsed := time.Since(start).Nanoseconds()
	runtime.ReadMemStats(&after)
	for _, p := range out {
		result = hashPrefix(result, p)
	}
	fmt.Println(elapsed, reflect.TypeFor[netip.Prefix]().Size(), result,
		after.Mallocs-before.Mallocs, after.TotalAlloc-before.TotalAlloc)
}
