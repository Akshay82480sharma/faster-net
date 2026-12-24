package downloader

import (
	"context"
	"sync"
	"time"

	"faster-net/internal/logx"
)

// Block is one piece of the file, handed to whichever connection asks for work next.
type Block struct {
	Index    int   `json:"index"`
	Start    int64 `json:"start"`
	End      int64 `json:"end"`
	Attempts int   `json:"attempts"`
}

func (b *Block) size() int64 { return b.End - b.Start + 1 }

// stallAfter is how long a block may go without a byte before an idle connection takes it over.
const stallAfter = 3500 * time.Millisecond

// lease is one connection's right to download a block. When another connection takes the block
// over, the old lease is worth nothing: its result, good or bad, is ignored.
type lease struct {
	block       *Block
	workerID    int
	adapterName string
	lastByteAt  time.Time
	bytesRead   int64
	ctx         context.Context
	cancel      context.CancelFunc
}

// BlockPool hands out the blocks that are still missing.
type BlockPool struct {
	mu        sync.Mutex
	blocks    []*Block
	pending   []*Block
	inFlight  map[int]*lease
	completed []bool
	doneCount int
	doneBytes int64
}

// newBlockPool splits a file of totalSize bytes. have lists the blocks an earlier run finished.
func newBlockPool(totalSize, blockSize int64, have []int) *BlockPool {
	n := int((totalSize + blockSize - 1) / blockSize)
	bp := &BlockPool{inFlight: map[int]*lease{}, completed: make([]bool, n)}
	for i := range n {
		start := int64(i) * blockSize
		bp.blocks = append(bp.blocks, &Block{Index: i, Start: start, End: min(start+blockSize, totalSize) - 1})
	}
	for _, i := range have {
		if i >= 0 && i < n && !bp.completed[i] {
			bp.completed[i] = true
			bp.doneCount++
			bp.doneBytes += bp.blocks[i].size()
		}
	}
	for i, b := range bp.blocks {
		if !bp.completed[i] {
			bp.pending = append(bp.pending, b)
		}
	}
	return bp
}

// Pop waits for the next block to download: a missing one, or one that stalled on another connection.
// It returns nil once every block is done or ctx ends.
func (bp *BlockPool) Pop(ctx context.Context, workerID int, adapterName string) *lease {
	for {
		if ctx.Err() != nil {
			return nil
		}
		bp.mu.Lock()
		if bp.doneCount == len(bp.blocks) {
			bp.mu.Unlock()
			return nil
		}
		var b *Block
		if len(bp.pending) > 0 {
			b, bp.pending = bp.pending[0], bp.pending[1:]
		} else {
			for _, l := range bp.inFlight {
				if idle := time.Since(l.lastByteAt); idle > stallAfter && l.workerID != workerID {
					logx.Printf("[downloader] connection %d (%s) takes over block %d from %s, silent for %v\n",
						workerID, adapterName, l.block.Index, l.adapterName, idle.Round(100*time.Millisecond))
					l.cancel()
					b = l.block
					break
				}
			}
		}
		if b != nil {
			l := &lease{block: b, workerID: workerID, adapterName: adapterName, lastByteAt: time.Now()}
			l.ctx, l.cancel = context.WithCancel(ctx)
			bp.inFlight[b.Index] = l
			bp.mu.Unlock()
			return l
		}
		bp.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Progress records n more bytes for a lease.
func (bp *BlockPool) Progress(l *lease, n int64) {
	bp.mu.Lock()
	l.bytesRead += n
	l.lastByteAt = time.Now()
	bp.mu.Unlock()
}

// Done marks a lease's block as complete. It reports whether the lease still held the block.
func (bp *BlockPool) Done(l *lease) bool {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	l.cancel()
	if bp.inFlight[l.block.Index] != l {
		return false
	}
	delete(bp.inFlight, l.block.Index)
	bp.completed[l.block.Index] = true
	bp.doneCount++
	bp.doneBytes += l.block.size()
	return true
}

// Failed puts a lease's block at the head of the queue and returns how often it has failed now. held is
// false if another connection has taken the block over. count says whether this one counts against the block.
func (bp *BlockPool) Failed(l *lease, count bool) (tries int, held bool) {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	l.cancel()
	if bp.inFlight[l.block.Index] != l {
		return 0, false
	}
	delete(bp.inFlight, l.block.Index)
	if count {
		l.block.Attempts++
	}
	bp.pending = append([]*Block{l.block}, bp.pending...)
	return l.block.Attempts, true
}

// Count returns how many bytes and blocks are there. Bytes of a block that is fetched again are
// counted once.
func (bp *BlockPool) Count() (bytes int64, blocks int) {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	bytes = bp.doneBytes
	for _, l := range bp.inFlight {
		bytes += min(l.bytesRead, l.block.size())
	}
	return bytes, bp.doneCount
}

// Complete reports whether every block is done.
func (bp *BlockPool) Complete() bool {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	return bp.doneCount == len(bp.blocks)
}

// Finished lists the blocks that are done, for resuming later.
func (bp *BlockPool) Finished() []int {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	out := make([]int, 0, bp.doneCount)
	for i, ok := range bp.completed {
		if ok {
			out = append(out, i)
		}
	}
	return out
}

// computeBlockSize picks the block size. Small blocks share the work evenly over links of
// different speed.
func computeBlockSize(totalSize int64) int64 {
	const mb = 1 << 20
	switch {
	case totalSize <= 4*mb:
		return mb / 2
	case totalSize <= 32*mb:
		return mb
	case totalSize <= 128*mb:
		return 2 * mb
	case totalSize <= 1024*mb:
		return 4 * mb
	default: // never more than about 65,000 blocks, whatever size a server claims
		return max(8*mb, totalSize/65536/mb*mb+mb)
	}
}
