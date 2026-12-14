package handler

import (
	"testing"

	"github.com/free5gc/ngap/ie"
	ngapMessage "github.com/free5gc/ngap/message"
	"github.com/free5gc/tngf/pkg/context"
)

// Regression for free5gc/free5gc#1427. A global RAN ID hit must not
// authorize a release on behalf of another AMF.
func TestUEContextReleaseCommandAMFOwnership(t *testing.T) {
	const ranID, amfID int64 = 42, 77
	pair := func(id int64) *ie.UENGAPIDPair {
		return &ie.UENGAPIDPair{
			RANUENGAPID: &ie.RANUENGAPID{Value: id},
			AMFUENGAPID: &ie.AMFUENGAPID{Value: amfID},
		}
	}

	for _, tc := range []struct {
		name            string
		ids             ie.UENGAPIDsAlt
		otherSender     bool
		unattached      bool
		senderCollision bool
		wantCalls       int
		wantSenderUE    bool
	}{
		{name: "pair/other AMF", ids: pair(ranID), otherSender: true},
		{name: "pair/other AMF with colliding sender UE", ids: pair(ranID), otherSender: true, senderCollision: true},
		{name: "pair/owning AMF", ids: pair(ranID), wantCalls: 1},
		{name: "pair/no owner", ids: pair(ranID), unattached: true},
		{name: "pair/fallback to owner", ids: pair(ranID + 1), wantCalls: 1},
		{
			name:      "pair/no RAN ID fallback to owner",
			ids:       &ie.UENGAPIDPair{AMFUENGAPID: &ie.AMFUENGAPID{Value: amfID}},
			wantCalls: 1,
		},
		{name: "AMF ID/owner", ids: &ie.AMFUENGAPID{Value: amfID}, wantCalls: 1},
		{name: "AMF ID/other AMF", ids: &ie.AMFUENGAPID{Value: amfID}, otherSender: true},
		{
			name:            "AMF ID/other AMF with colliding sender UE",
			ids:             &ie.AMFUENGAPID{Value: amfID},
			otherSender:     true,
			senderCollision: true,
			wantCalls:       1,
			wantSenderUE:    true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := &context.TNGFContext{}
			owner := &context.TNGFAMF{TngfUeList: make(map[int64]*context.TNGFUe)}
			ue := &context.TNGFUe{RanUeNgapId: ranID, AmfUeNgapId: amfID}
			if !tc.unattached {
				ue.AMF = owner
				owner.TngfUeList[ranID] = ue
			}
			pool.UePool.Store(ranID, ue)
			before := ue.AMF

			sender := owner
			var senderUE *context.TNGFUe
			if tc.otherSender {
				sender = &context.TNGFAMF{TngfUeList: make(map[int64]*context.TNGFUe)}
				if tc.senderCollision {
					senderUE = &context.TNGFUe{RanUeNgapId: 100, AmfUeNgapId: amfID, AMF: sender}
					sender.TngfUeList[senderUE.RanUeNgapId] = senderUE
					pool.UePool.Store(senderUE.RanUeNgapId, senderUE)
				}
			}

			wantUE := ue
			if tc.wantSenderUE {
				wantUE = senderUE
			}

			msg := &ngapMessage.UEContextReleaseCommand{
				UENGAPIDs: &ie.UENGAPIDs{Choice: tc.ids},
				Cause:     buildCause(&ie.CauseRadioNetwork{Value: ie.CauseRadioNetworkPresentUserInactivity}),
			}

			// Stop at the release boundary. No IKE, SCTP or timers are needed.
			calls := 0
			handleUEContextReleaseCommand(pool, sender, msg, func(a *context.TNGFAMF, u *context.TNGFUe) bool {
				calls++
				if a != sender || u != wantUE {
					t.Error("release received an unexpected AMF or UE")
				}
				return true
			})
			if calls != tc.wantCalls {
				t.Errorf("release calls = %d, want %d", calls, tc.wantCalls)
			}
			if got, ok := pool.UePoolLoad(ranID); !ok || got != ue || ue.AMF != before {
				t.Error("handler changed the UE pool or AMF association before release")
			}
			if got, ok := owner.TngfUeList[ranID]; ok == tc.unattached || (ok && got != ue) {
				t.Error("handler changed the owning AMF's UE list before release")
			}
			if senderUE != nil {
				if got, ok := pool.UePoolLoad(senderUE.RanUeNgapId); !ok || got != senderUE || senderUE.AMF != sender {
					t.Error("handler changed the sender UE before release")
				}
				if got, ok := sender.TngfUeList[senderUE.RanUeNgapId]; !ok || got != senderUE {
					t.Error("handler changed the sender AMF's UE list before release")
				}
			}
		})
	}
}
