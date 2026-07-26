package timeline

import (
	"container/heap"
	"context"
	"sort"

	"github.com/armorking/sepia/internal/domain"
)

func Less(a, b domain.EventRecord) bool {
	if (a.TimestampUTC == nil) != (b.TimestampUTC == nil) {
		return a.TimestampUTC != nil
	}
	if a.TimestampUTC != nil && !a.TimestampUTC.Equal(*b.TimestampUTC) {
		return a.TimestampUTC.Before(*b.TimestampUTC)
	}
	keysA := []string{a.TimestampOriginal, a.HostID, a.RawReference.ArtifactID, a.EventType, a.EventID}
	keysB := []string{b.TimestampOriginal, b.HostID, b.RawReference.ArtifactID, b.EventType, b.EventID}
	for i := range keysA {
		if keysA[i] != keysB[i] {
			return keysA[i] < keysB[i]
		}
	}
	if a.RawReference.Offset != b.RawReference.Offset {
		return a.RawReference.Offset < b.RawReference.Offset
	}
	return a.RawReference.Line < b.RawReference.Line
}

func Sort(events []domain.EventRecord) {
	sort.SliceStable(events, func(i, j int) bool { return Less(events[i], events[j]) })
}

type item struct {
	event  domain.EventRecord
	stream int
}
type eventHeap []item

func (h eventHeap) Len() int           { return len(h) }
func (h eventHeap) Less(i, j int) bool { return Less(h[i].event, h[j].event) }
func (h eventHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *eventHeap) Push(x any)        { *h = append(*h, x.(item)) }
func (h *eventHeap) Pop() any          { old := *h; x := old[len(old)-1]; *h = old[:len(old)-1]; return x }

// Merge consumes individually sorted streams and emits a globally sorted one.
func Merge(ctx context.Context, streams []<-chan domain.EventRecord, emit func(domain.EventRecord) error) error {
	h := &eventHeap{}
	for i, stream := range streams {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e, ok := <-stream:
			if ok {
				heap.Push(h, item{e, i})
			}
		}
	}
	for h.Len() > 0 {
		it := heap.Pop(h).(item)
		if err := emit(it.event); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e, ok := <-streams[it.stream]:
			if ok {
				heap.Push(h, item{e, it.stream})
			}
		}
	}
	return nil
}
