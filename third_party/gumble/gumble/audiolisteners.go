package gumble

import "sync"

type audioEventItem struct {
	parent     *AudioListeners
	prev, next *audioEventItem
	listener   AudioListener
	detached   bool // guarded by parent.mu

	// streams is only used by the goroutine that reads from the server, which is the only
	// one that sends on the channels and so the only one that may close them.
	streams map[*User]chan *AudioPacket
}

// Detach ends the streams of the listener as well, when the next packet arrives.
func (e *audioEventItem) Detach() {
	e.parent.mu.Lock()
	defer e.parent.mu.Unlock()
	if e.detached {
		return
	}
	e.detached = true
	e.parent.ended = append(e.parent.ended, e)
	if e.prev == nil {
		e.parent.head = e.next
	} else {
		e.prev.next = e.next
	}
	if e.next == nil {
		e.parent.tail = e.prev
	} else {
		e.next.prev = e.prev
	}
}

// AudioListeners is a list of audio listeners. Each attached listener is
// called in sequence when a new user audio stream begins.
type AudioListeners struct {
	mu         sync.Mutex
	head, tail *audioEventItem
	ended      []*audioEventItem // detached, with streams still to be closed
}

// attached returns the listeners after closing the streams of those detached since. Like
// endStreams it is only for the goroutine that reads from the server.
func (e *AudioListeners) attached() (items []*audioEventItem) {
	e.mu.Lock()
	ended := e.ended
	e.ended = nil
	for item := e.head; item != nil; item = item.next {
		items = append(items, item)
	}
	e.mu.Unlock()
	for _, item := range ended {
		for user := range item.streams {
			item.endStream(user)
		}
	}
	return items
}

// endStreams closes the streams of a user who is gone. Every listener has a goroutine that
// waits for the next packet of the user, which would otherwise wait for ever.
func (e *AudioListeners) endStreams(user *User) {
	for _, item := range e.attached() {
		item.endStream(user)
	}
}

func (e *audioEventItem) endStream(user *User) {
	if ch := e.streams[user]; ch != nil {
		delete(e.streams, user)
		close(ch)
	}
}

// Attach adds a new audio listener to the end of the current list of listeners.
func (e *AudioListeners) Attach(listener AudioListener) Detacher {
	e.mu.Lock()
	defer e.mu.Unlock()
	item := &audioEventItem{
		parent:   e,
		prev:     e.tail,
		listener: listener,
		streams:  make(map[*User]chan *AudioPacket),
	}
	if e.tail == nil {
		e.head = item
	} else {
		e.tail.next = item
	}
	// tail must advance to the newly appended item on every Attach, not just
	// the first. Left stale it keeps pointing at whatever was attached first,
	// so the third Attach overwrites the second's next pointer (that listener
	// disappears from the list), and an Attach after the head item detaches
	// links onto an item that is no longer in the list. Either way the
	// listener is unreachable from head and never receives audio.
	//
	// A Detach+Attach cycle with a single listener happens to recover, because
	// Detach resets tail to nil - which is what makes this look intermittent.
	e.tail = item
	return item
}
