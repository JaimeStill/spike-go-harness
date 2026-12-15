package session

import "slices"

// LastAnswer returns the entries of the last answer on the current branch, from its first Begin, and
// whether an answer that begins now goes on with it. An answer that stops, or whose process dies, goes on in
// the one after it, so one answer may hold several Begins, and Ends whose outcome is Stopped. It is over at
// an End with any other outcome, and its entries end there. Both are zero when no answer began on the branch.
//
// An answer that a Move or a Fork breaks into isn't gone on with, as Session.Unfinished has it, unless a call
// waits there: the next Begin then starts another. A fork's answer may hold copied entries.
func (s *Session) LastAnswer() (entries []Entry, open bool) {
	s.mu.RLock()
	path, at := s.tree.path(s.tree.leaf), s.tree.at
	s.mu.RUnlock()
	var calls turnCalls
	start, end := 0, 0
	for i, n := range path {
		if i > 0 && (n.Position != path[i-1].Position+1 || n.Copied != path[i-1].Copied) {
			open = open && calls.awaiting()
		}
		if _, begins := n.Data.(Begin); begins && !open {
			start, open = i, true
		}
		if open {
			end = i + 1
		}
		if ended, ends := n.Data.(End); ends {
			open = open && ended.Outcome == Stopped
		}
		calls, _ = calls.after(n)
	}
	if len(path) > 0 && (path[len(path)-1].Position != at || path[len(path)-1].Copied) {
		open = open && calls.awaiting()
	}
	return entriesOf(path[start:end]), open
}

func (t turnCalls) awaiting() bool {
	return slices.ContainsFunc(t.open(), func(c turnCall) bool { return c.State == Waiting })
}
