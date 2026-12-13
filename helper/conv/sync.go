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
	if projIt == nil {
		projIt = transcript.LeanItem(rawIt, opts.ImageRefs, opts.LeanSteps)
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
	hashes := make([][16]byte, len(rawItems))
	for i, rawIt := range rawItems {
		var projIt *transcript.Item
		if i < len(projected) {
			projIt = projected[i]
		}
		hashes[i] = c.itemHash(rawIt, projIt, opts)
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

func (c *Conversation) syncState(opts Options, preProjected []*transcript.Item) (epoch, digest, prevDigest string, hashes [][16]byte) {
	rawItems := c.r.Items
	hashes = c.itemHashesFor(rawItems, preProjected, opts)
	digest = prefixDigest(hashes)
	if len(hashes) > 0 {
		prevDigest = prefixDigest(hashes[:len(hashes)-1])
	}
	epoch = c.itemsEpoch(rawItems, hashes)
	return epoch, digest, prevDigest, hashes
}

func (c *Conversation) attachSyncCursor(opts Options, msg *itemsMsg, preProjected []*transcript.Item) {
	if msg == nil {
		return
	}
	epoch, digest, prevDigest, _ := c.syncState(opts, preProjected)
	msg.Epoch = epoch
	msg.Digest = digest
	msg.PrevDigest = prevDigest
}

func (c *Conversation) buildSyncOutcome(
	opts Options,
	convName string,
	hint *sessionproto.SyncHint,
) (unchanged bool, epoch, digest, prevDigest string, msg *itemsMsg) {
	rawItems := c.r.Items
	epoch, digest, prevDigest, hashes := c.syncState(opts, nil)
	sameEpoch := hint != nil && hint.Epoch != "" && epoch == hint.Epoch && c.earlier == hint.Earlier
	switch {
	case sameEpoch && len(rawItems) == hint.Count && digest == hint.Digest:
		return true, epoch, digest, prevDigest, nil
	case sameEpoch && hint.Count > 0 && len(rawItems) > hint.Count && prefixDigest(hashes[:hint.Count]) == hint.Digest:
		return false, epoch, digest, prevDigest, &itemsMsg{
			Type:       "conv.items",
			Conv:       convName,
			At:         hint.Count,
			Remove:     0,
			Items:      nonNilSlice(itemsFor(opts, rawItems[hint.Count:])),
			Epoch:      epoch,
			Digest:     digest,
			PrevDigest: prevDigest,
		}
	case sameEpoch && hint.Count > 0 && len(rawItems) >= hint.Count &&
		(hint.Count == 1 || (hint.PrevDigest != "" && prefixDigest(hashes[:hint.Count-1]) == hint.PrevDigest)):
		return false, epoch, digest, prevDigest, &itemsMsg{
			Type:       "conv.items",
			Conv:       convName,
			At:         hint.Count - 1,
			Remove:     1,
			Items:      nonNilSlice(itemsFor(opts, rawItems[hint.Count-1:])),
			Epoch:      epoch,
			Digest:     digest,
			PrevDigest: prevDigest,
		}
	default:
		return false, epoch, digest, prevDigest, &itemsMsg{
			Type:       "conv.items",
			Conv:       convName,
			Full:       true,
			Items:      nonNilSlice(itemsFor(opts, rawItems)),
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
	var state map[string]json.RawMessage
	if initialFull {
		state = maps.Clone(nowState)
		state["full"] = raw(true)
	} else {
		state = stateDeltaFrom(cur.lastState, nowState)
		cur.lastState = nowState
	}
	if unchanged {
		if state == nil {
			state = map[string]json.RawMessage{}
		}
		state["items_sync"] = raw("unchanged")
		state["items_epoch"] = raw(epoch)
		state["items_digest"] = raw(digest)
		state["items_prev_digest"] = raw(prevDigest)
	}
	if len(state) > 0 {
		c.sendStateToClient(client, name, state, opts)
	}
	if !unchanged {
		c.send(client, msg)
	}
	cur.published.update(c.r.Items, 0, 0)
	cur.needFullItems = false
	c.finishClientPush(cur, opts, now)
}
