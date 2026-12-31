// SPDX-License-Identifier: BSD-3-Clause
// SPDX-FileCopyrightText: Copyright (c) 2026 Spiral Pool Contributors

package coin

import (
	"encoding/hex"
	"testing"
)

// encodeCashAddrPayload encodes a raw payload (version byte + hash) as a CashAddr
// with a valid checksum, so malformed payloads reach the version-byte checks.
func encodeCashAddrPayload(t *testing.T, prefix string, payload []byte) string {
	t.Helper()
	const charset = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	values, err := bchConvertBits(payload, 8, 5, true)
	if err != nil {
		t.Fatal(err)
	}
	sum := cashAddrPrefixExpand(prefix)
	for _, v := range values {
		sum = append(sum, uint64(v))
	}
	mod := cashAddrPolymod(append(sum, make([]uint64, 8)...))
	for i := 0; i < 8; i++ {
		values = append(values, byte(mod>>uint(5*(7-i)))&0x1f)
	}
	out := prefix + ":"
	for _, v := range values {
		out += string(charset[v])
	}
	return out
}

// countingHash returns the n-byte hash 00 01 02 ...
func countingHash(n int) []byte {
	h := make([]byte, n)
	for i := range h {
		h[i] = byte(i)
	}
	return h
}

// The address and scripts of issue #22: the size bits of the version byte were never
// read, so this P2SH32 address was paid as P2SH to the first 20 bytes of its hash.
func TestBitcoinCashP2SH32PaysTheFullHash(t *testing.T) {
	const bare = "pvqqzqsrqszsvpcgpy9qkrqdpc83qygjzv2p29shrqv35xcur50p7h2c7ctj5"
	const want = "aa20000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f87"

	if got := encodeCashAddrPayload(t, "bitcoincash", append([]byte{0x0b}, countingHash(32)...)); got != "bitcoincash:"+bare {
		t.Fatalf("test encoder produced %s", got)
	}
	c := NewBitcoinCashCoin()
	for _, addr := range []string{"bitcoincash:" + bare, bare} {
		if _, typ, err := c.DecodeAddress(addr); err != nil || typ != AddressTypeP2SH32 {
			t.Fatalf("DecodeAddress(%s) = %v, %v; want P2SH32", addr, typ, err)
		}
		script, err := c.BuildCoinbaseScript(CoinbaseParams{PoolAddress: addr})
		if err != nil {
			t.Fatal(err)
		}
		if got := hex.EncodeToString(script); got != want {
			t.Errorf("script for %s\n got %s\nwant %s", addr, got, want)
		}
	}
}

// Every CashAddr coin must refuse, rather than truncate, a hash it cannot pay to.
func TestCashAddrHashSizeIsEnforced(t *testing.T) {
	coins := []struct {
		coin   Coin
		prefix string
		p2sh32 bool
	}{
		{NewBitcoinCashCoin(), "bitcoincash", true},
		{NewBitcoinCashIICoin(), "bitcoincashii", false},
		{NewECashCoin(), "ecash", false},
	}
	cases := []struct {
		name    string
		version byte
		hashLen int
		want    AddressType // Unknown: must be refused
	}{
		{"P2PKH", 0x00, 20, AddressTypeP2PKH},
		{"P2SH", 0x08, 20, AddressTypeP2SH},
		{"P2SH32", 0x0b, 32, AddressTypeP2SH32},
		{"P2PKH with a 32-byte hash", 0x03, 32, AddressTypeUnknown},
		{"P2SH with a 24-byte hash", 0x09, 24, AddressTypeUnknown},
		{"P2SH with a 64-byte hash", 0x0f, 64, AddressTypeUnknown},
		{"32 bytes declared as 20", 0x08, 32, AddressTypeUnknown},
		{"20 bytes declared as 32", 0x0b, 20, AddressTypeUnknown},
		{"one byte too many", 0x08, 21, AddressTypeUnknown},
		{"token-aware P2PKH", 0x10, 20, AddressTypeUnknown},
		{"reserved bit set", 0x88, 20, AddressTypeUnknown},
	}
	for _, cc := range coins {
		for _, tc := range cases {
			want := tc.want
			if want == AddressTypeP2SH32 && !cc.p2sh32 {
				want = AddressTypeUnknown
			}
			addr := encodeCashAddrPayload(t, cc.prefix, append([]byte{tc.version}, countingHash(tc.hashLen)...))
			hash, typ, err := cc.coin.DecodeAddress(addr)
			if typ != want || (err != nil) != (want == AddressTypeUnknown) {
				t.Errorf("%s %s: got type %v, err %v; want %v", cc.coin.Symbol(), tc.name, typ, err, want)
			}
			if err == nil && len(hash) != tc.hashLen {
				t.Errorf("%s %s: %d-byte hash, want %d", cc.coin.Symbol(), tc.name, len(hash), tc.hashLen)
			}
			if _, err := cc.coin.BuildCoinbaseScript(CoinbaseParams{PoolAddress: addr}); (err != nil) != (want == AddressTypeUnknown) {
				t.Errorf("%s %s: BuildCoinbaseScript err = %v", cc.coin.Symbol(), tc.name, err)
			}
		}
	}

	// BCH2 regtest addresses carry the bchreg: prefix from v27.0.4.
	regtest := encodeCashAddrPayload(t, "bchreg", append([]byte{0x00}, countingHash(20)...))
	if _, typ, err := NewBitcoinCashIICoin().DecodeAddress(regtest); err != nil || typ != AddressTypeP2PKH {
		t.Errorf("BCH2 regtest address: got type %v, err %v; want P2PKH", typ, err)
	}

	// BCH2 also accepts a bare address, without checking its checksum.
	bare := encodeCashAddrPayload(t, "bitcoincashii", append([]byte{0x0b}, countingHash(32)...))[len("bitcoincashii:"):]
	if _, typ, err := NewBitcoinCashIICoin().DecodeAddress(bare); err == nil {
		t.Errorf("BCH2 accepted a bare P2SH32 address as %v", typ)
	}
}
