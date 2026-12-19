package storage

import "testing"

func TestUpgradeSkin(t *testing.T) {
	for from, want := range map[string]string{
		"speaker": "tv", "tv": "tv", "vinyl": "vinyl", "cd": "cd", "cassette": "cassette", "": "vinyl",
	} {
		st := AppState{Queue: []TrackItem{{Bvid: "BV1", Cid: 3}}, Volume: .35, Settings: AppSettings{Skin: from}}
		ensureDefaults(&st)
		if st.Settings.Skin != want || len(st.Queue) != 1 || st.Queue[0].Cid != 3 || st.Volume != .35 {
			t.Errorf("migrating %q: %+v", from, st)
		}
	}
}
