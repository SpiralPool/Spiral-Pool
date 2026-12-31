// SPDX-License-Identifier: BSD-3-Clause
// SPDX-FileCopyrightText: Copyright (c) 2026 Spiral Pool Contributors

package v2

import (
	"math"
	"testing"
)

// encodeOpenChannel encodes an OpenStandardMiningChannel, or the
// OpenExtendedMiningChannel carrying the same fields.
func encodeOpenChannel(t *testing.T, open OpenStandardMiningChannel, extended bool) []byte {
	t.Helper()
	var msg []byte
	var err error
	if extended {
		msg, err = EncodeOpenExtendedMiningChannel(&OpenExtendedMiningChannel{OpenStandardMiningChannel: open, MinExtranonceSize: 4})
	} else {
		msg, err = EncodeOpenStandardMiningChannel(&open)
	}
	if err != nil {
		t.Fatal(err)
	}
	return msg
}

// A proxy MUST open its channel with nominal_hash_rate 0.0 while no mining devices
// are connected yet (Mining Protocol 5.3.2), and the Stratum Reference
// Implementation's translator does in aggregated mode with vardiff. Such an open
// got no reply at all, so the proxy never had a channel or work. It gets its
// channel, within max_target, and the current job; the UpdateChannel with 0.0 it
// sends when its devices leave is accepted too.
func TestSV2OpenChannel_ZeroHashrateMeansNoDevicesYet(t *testing.T) {
	maxTarget := NBitsToU256(0x1d00ffff)
	open := OpenStandardMiningChannel{RequestID: 7, UserIdentity: "minerA.rig1", NominalHashRate: 0, MaxTarget: maxTarget}

	for _, extended := range []bool{false, true} {
		pool := newSV2TestPool()
		srv, _ := startSV2TestServer(t, pool)
		client := dialSV2(t, srv)
		client.setup()
		client.send(encodeOpenChannel(t, open, extended))

		var requestID, channelID uint32
		var target [32]byte
		if extended {
			success, err := DecodeOpenExtendedMiningChannelSuccess(client.expect(MsgOpenExtendedMiningChannelSuccess))
			if err != nil {
				t.Fatal(err)
			}
			requestID, channelID, target = success.RequestID, success.ChannelID, success.Target
			client.expect(MsgNewExtendedMiningJob)
		} else {
			success, err := DecodeOpenStandardMiningChannelSuccess(client.expect(MsgOpenStandardMiningChannelSuccess))
			if err != nil {
				t.Fatal(err)
			}
			requestID, channelID, target = success.RequestID, success.ChannelID, success.Target
			client.expect(MsgNewMiningJob)
		}
		client.expect(MsgSetNewPrevHash)
		if requestID != open.RequestID {
			t.Errorf("extended=%v: request_id %d, want %d", extended, requestID, open.RequestID)
		}
		if got := U256ToTarget(target); got.Sign() <= 0 || got.Cmp(U256ToTarget(maxTarget)) > 0 {
			t.Errorf("extended=%v: channel target %x is not within max_target %x", extended, got, U256ToTarget(maxTarget))
		}

		tighter := NBitsToU256(0x1c00ffff)
		client.send(EncodeUpdateChannel(&UpdateChannel{ChannelID: channelID, NominalHashRate: 0, MaximumTarget: tighter}))
		setTarget, err := DecodeSetTarget(client.expect(MsgSetTarget))
		if err != nil {
			t.Fatal(err)
		}
		if got := U256ToTarget(setTarget.MaxTarget); got.Cmp(U256ToTarget(tighter)) > 0 {
			t.Errorf("extended=%v: SetTarget %x after UpdateChannel with 0.0 exceeds max_target %x", extended, got, U256ToTarget(tighter))
		}
	}
}

// An open the pool refuses is answered with OpenMiningChannel.Error carrying its
// request_id: a client cannot tell an unanswered open from a slow one, and waits.
// NaN, infinite and negative hashrates are refused that way, and the connection
// stays usable for a valid open.
func TestSV2OpenChannel_InvalidHashrateIsRefused(t *testing.T) {
	rates := []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1)), -1}

	for _, extended := range []bool{false, true} {
		pool := newSV2TestPool()
		srv, _ := startSV2TestServer(t, pool)
		client := dialSV2(t, srv)
		client.setup()

		for i, hashrate := range rates {
			requestID := uint32(20 + i)
			client.send(encodeOpenChannel(t, OpenStandardMiningChannel{RequestID: requestID, UserIdentity: "minerA.rig1", NominalHashRate: hashrate}, extended))
			refused, err := DecodeOpenMiningChannelError(client.expect(MsgOpenMiningChannelError))
			if err != nil {
				t.Fatal(err)
			}
			if refused.RequestID != requestID || refused.ErrorCode != ErrCodeInvalidNominalHashrate {
				t.Errorf("extended=%v, hashrate %v: %+v, want request_id %d and %q",
					extended, hashrate, refused, requestID, ErrCodeInvalidNominalHashrate)
			}
		}

		client.send(encodeOpenChannel(t, OpenStandardMiningChannel{RequestID: 30, UserIdentity: "minerA.rig1", NominalHashRate: 1e6}, extended))
		if extended {
			client.expect(MsgOpenExtendedMiningChannelSuccess)
		} else {
			client.expect(MsgOpenStandardMiningChannelSuccess)
		}
	}
}
