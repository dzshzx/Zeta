package conv

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"maps"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type itemHashKey struct {
	item      *transcript.Item
	imageRefs bool
	leanSteps bool
}

type itemHashVal struct {
	rev int
	sum [16]byte
}

func cloneSyncHint(h *sessionproto.SyncHint) *sessionproto.SyncHint {
	if h == nil {
		return nil
	}
	cp := *h
	return &cp
}

func (c *Conversation) itemHash(rawIt, projIt *transcript.Item, opts Options) [16]byte {
	if c.itemHashes == nil {
		c.itemHashes = map[itemHashKey]itemHashVal{}
	}
	key := itemHashKey{item: rawIt, imageRefs: opts.ImageRefs, leanSteps: opts.LeanSteps}
	rev := rawIt.Rev()
	if cached, ok := c.itemHashes[key]; ok && cached.rev == rev {
		return cached.sum
	}
	b, _ := json.Marshal(projIt)
	full := sha256.Sum256(b)
	var sum [16]byte
	copy(sum[:], full[:16])
	c.itemHashes[key] = itemHashVal{rev: rev, sum: sum}
	return sum
}

func (c *Conversation) pruneItemHashes(rawItems []*transcript.Item) {
	if len(c.itemHashes) <= len(rawItems)*4+64 {
		return
	}
	present := make(map[*transcript.Item]struct{}, len(rawItems))
	for _, it := range rawItems {
		present[it] = struct{}{}
	}
	for k := range c.itemHashes {
		if _, ok := present[k.item]; !ok {
			delete(c.itemHashes, k)
		}
	}
}

func (c *Conversation) itemHashesFor(rawItems, projected []*transcript.Item, opts Options) [][16]byte {
	hashes := make([][16]byte, len(projected))
	for i := range projected {
		hashes[i] = c.itemHash(rawItems[i], projected[i], opts)
	}
	c.pruneItemHashes(rawItems)
	return hashes
}

func prefixDigest(hashes [][16]byte) string {
	if len(hashes) == 0 {
		return ""
	}
	h := sha256.New()
	for i := range hashes {
		_, _ = h.Write(hashes[i][:])
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

func writeHashString(h interface{ Write([]byte) (int, error) }, s string) {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(s)))
	_, _ = h.Write(lenBuf[:])
	_, _ = h.Write([]byte(s))
}

func (c *Conversation) itemsEpoch(projected []*transcript.Item, hashes [][16]byte) string {
	h := sha256.New()
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], c.epochGen)
	_, _ = h.Write(buf[:])
	binary.BigEndian.PutUint64(buf[:], uint64(c.earlier))
	_, _ = h.Write(buf[:])
	writeHashString(h, c.earlierAnchor)
	if len(projected) > 0 {
		_, _ = h.Write([]byte{1})
		writeHashString(h, projected[0].ID)
		_, _ = h.Write(hashes[0][:])
	} else {
		_, _ = h.Write([]byte{0})
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

func (c *Conversation) syncState(opts Options) (projected []*transcript.Item, epoch, digest, prevDigest string, hashes [][16]byte) {
	rawItems := c.r.Items
	projected = itemsFor(opts, rawItems)
	hashes = c.itemHashesFor(rawItems, projected, opts)
	digest = prefixDigest(hashes)
	if len(hashes) > 0 {
		prevDigest = prefixDigest(hashes[:len(hashes)-1])
	}
	epoch = c.itemsEpoch(projected, hashes)
	return projected, epoch, digest, prevDigest, hashes
}

func (c *Conversation) attachSyncCursor(opts Options, msg *itemsMsg) {
	if msg == nil {
		return
	}
	_, epoch, digest, prevDigest, _ := c.syncState(opts)
	msg.Epoch = epoch
	msg.Digest = digest
	msg.PrevDigest = prevDigest
}

func (c *Conversation) buildSyncOutcome(
	opts Options,
	convName string,
	hint *sessionproto.SyncHint,
) (unchanged bool, epoch, digest, prevDigest string, msg *itemsMsg) {
	projected, epoch, digest, prevDigest, hashes := c.syncState(opts)
	sameEpoch := hint != nil && hint.Epoch != "" && epoch == hint.Epoch && c.earlier == hint.Earlier
	switch {
	case sameEpoch && len(projected) == hint.Count && digest == hint.Digest:
		return true, epoch, digest, prevDigest, nil
	case sameEpoch && hint.Count > 0 && len(projected) > hint.Count && prefixDigest(hashes[:hint.Count]) == hint.Digest:
		return false, epoch, digest, prevDigest, &itemsMsg{
			Type:       "conv.items",
			Conv:       convName,
			At:         hint.Count,
			Remove:     0,
			Items:      nonNilSlice(projected[hint.Count:]),
			Epoch:      epoch,
			Digest:     digest,
			PrevDigest: prevDigest,
		}
	case sameEpoch && hint.Count > 0 && len(projected) >= hint.Count &&
		(hint.Count == 1 || (hint.PrevDigest != "" && prefixDigest(hashes[:hint.Count-1]) == hint.PrevDigest)):
		return false, epoch, digest, prevDigest, &itemsMsg{
			Type:       "conv.items",
			Conv:       convName,
			At:         hint.Count - 1,
			Remove:     1,
			Items:      nonNilSlice(projected[hint.Count-1:]),
			Epoch:      epoch,
			Digest:     digest,
			PrevDigest: prevDigest,
		}
	default:
		return false, epoch, digest, prevDigest, &itemsMsg{
			Type:       "conv.items",
			Conv:       convName,
			Full:       true,
			Items:      nonNilSlice(projected),
			Epoch:      epoch,
			Digest:     digest,
			PrevDigest: prevDigest,
		}
	}
}

func (c *Conversation) applySyncStateFields(
	client int,
	name string,
	opts Options,
	cur *clientCursor,
	nowState map[string]json.RawMessage,
	hint *sessionproto.SyncHint,
	initialFull bool,
	now time.Time,
) {
	if c.cursorFenceStale(client, cur) {
		return
	}
	_, epoch, digest, prevDigest, msg := c.buildSyncOutcome(opts, name, hint)
	if c.cursorFenceStale(client, cur) {
		return
	}
	if msg != nil && cur != nil {
		msg.Slot = cur.slot
		msg.Fence = cur.fence
	}
	unchanged := msg == nil
	if initialFull {
		state := maps.Clone(nowState)
		state["full"] = raw(true)
		if unchanged {
			state["items_sync"] = raw("unchanged")
			state["items_epoch"] = raw(epoch)
			state["items_digest"] = raw(digest)
			state["items_prev_digest"] = raw(prevDigest)
		}
		c.sendStateToClient(client, name, state, opts)
		if !unchanged {
			c.send(client, msg)
		}
	} else {
		delta := stateDeltaFrom(cur.lastState, nowState)
		if unchanged {
			if delta == nil {
				delta = map[string]json.RawMessage{}
			}
			delta["items_sync"] = raw("unchanged")
			delta["items_epoch"] = raw(epoch)
			delta["items_digest"] = raw(digest)
			delta["items_prev_digest"] = raw(prevDigest)
			c.sendStateToClient(client, name, delta, opts)
		} else {
			if len(delta) > 0 {
				c.sendStateToClient(client, name, delta, opts)
			}
			c.send(client, msg)
		}
		cur.lastState = nowState
	}
	cur.published.update(c.r.Items, 0, 0)
	cur.needFullItems = false
	cur.dirty = false
	if !c.loadingHistory {
		cur.slot = ""
		cur.fence = 0
	}
	if opts.Away {
		cur.lastPush = now
	}
}
