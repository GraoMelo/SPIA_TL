package trust

import (
	"sync"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestStoreTOFUAndConflict(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	state, err := store.Observe("collector-1", []byte("first public key"))
	if err != nil || state != domain.TrustTOFUNew {
		t.Fatalf("first observation: state=%s err=%v", state, err)
	}
	state, err = store.Observe("collector-1", []byte("first public key"))
	if err != nil || state != domain.TrustTOFUTrusted {
		t.Fatalf("repeat observation: state=%s err=%v", state, err)
	}
	state, err = store.Observe("collector-1", []byte("other public key"))
	if err == nil || state != domain.TrustTOFUConflict {
		t.Fatalf("conflict: state=%s err=%v", state, err)
	}
}

func TestStoreConcurrentFirstObservationDoesNotRebind(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	keys := [][]byte{[]byte("first"), []byte("second")}
	states := make(chan domain.TrustState, len(keys))
	var wait sync.WaitGroup
	for _, key := range keys {
		wait.Add(1)
		go func() {
			defer wait.Done()
			state, _ := store.Observe("shared-id", key)
			states <- state
		}()
	}
	wait.Wait()
	close(states)
	counts := map[domain.TrustState]int{}
	for state := range states {
		counts[state]++
	}
	if counts[domain.TrustTOFUNew] != 1 || counts[domain.TrustTOFUConflict] != 1 {
		t.Fatalf("unexpected concurrent states: %+v", counts)
	}
}
