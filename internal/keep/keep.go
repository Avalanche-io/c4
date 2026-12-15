// Package keep answers one question for every tool that changes a folder
// toward a target: would a file's bytes be lost? `c4 patch` asks it before
// running with no store, and reconcile.Apply asks it before removing or
// overwriting without being told, so "lost" means one thing everywhere.
package keep

import (
	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
)

// TargetIDs is the C4 ID of every file the target holds.
func TargetIDs(entries []*c4m.Entry) map[c4.ID]bool {
	ids := make(map[c4.ID]bool)
	for _, e := range entries {
		if !e.IsDir() && !e.C4ID.IsNil() {
			ids[e.C4ID] = true
		}
	}
	return ids
}

// Lost reports whether a file holding the bytes id, which a change toward
// the target removes or writes over, would leave those bytes in the result
// nowhere: id is among none of the target's files (targetIDs). A file that
// couldn't be read has no C4 ID, so nothing says where else its bytes are,
// and it counts as lost. Bytes the target holds at another path are not
// lost: a run that moves or copies them there keeps them meanwhile in a
// hidden `.c4-stage-*` folder beside the file (reconcile.Apply's staging),
// which is where they are if the run is stopped part way.
func Lost(id c4.ID, targetIDs map[c4.ID]bool) bool {
	return id.IsNil() || !targetIDs[id]
}
