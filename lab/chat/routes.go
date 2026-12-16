package chat

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"

	"github.com/standards-lab/go-core/sse"
	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

// UnknownCursorType is the problem type of a cursor the stream refuses, in
// web-app-sdk's event contract.
const UnknownCursorType = "urn:standards-lab:problem:unknown-cursor"

const bodyLimit = 64 << 10

// Message is a message a person sends: its text, at most 64 KiB, up to four
// images and audio clips beside it, counted together, and at most one skill. Its answer takes
// the session's [Settings].
type Message struct {
	Text string `json:"text"`
	// Images are the message's images in order, each a base64 data URL of a PNG, JPEG, GIF, or
	// WebP image of at most 5 MiB, its bytes of the type it names.
	Images []string `json:"images,omitempty"`
	// Clips are the message's audio clips in order, each a base64 data URL of audio/wav: a WAV
	// file with a plain 44-byte header, then at most 5 minutes of 16 kHz mono 16-bit PCM, its
	// sizes those the header gives.
	Clips []string `json:"clips,omitempty"`
	// Skills names the skill the person chose for the message, by its full name, source:skill, or by a
	// bare one that one skill has. It is a list of at most one. With one, Text may be empty.
	Skills []string `json:"skills,omitempty"`
}

// Decisions is the body decisions are sent with: one [Decision] on each call
// the session waits on.
type Decisions struct {
	Decisions []Decision `json:"decisions"`
}

// Alias is a model alias a session's settings may name, and what becomes of
// the images and audio clips of a session whose answers call it.
type Alias struct {
	Name string `json:"name"`
	// Images is true when the alias's model takes images.
	Images bool `json:"images"`
	// Audio is true when the alias's model takes audio clips.
	Audio bool `json:"audio"`
	// ImagesCovered is true when a capability model is asked about the images a model doesn't
	// take. An alias with neither it nor Images sends none of its sessions' images anywhere.
	ImagesCovered bool `json:"images_covered"`
	// AudioCovered is true when a capability model transcribes the clips a model doesn't take.
	// An alias with neither it nor Audio sends none of its sessions' clips anywhere.
	AudioCovered bool `json:"audio_covered"`
}

// ModelList is the model aliases a session's settings may name, the
// preferred first.
type ModelList struct {
	Models []Alias `json:"models"`
}

// BranchList is a session's branches, the most recent activity first.
type BranchList struct {
	Branches []Branch `json:"branches"`
}

// RuleList is the rules in force in a session's own scope, in the order they were added.
type RuleList struct {
	Rules []SessionRule `json:"rules"`
}

// ArtifactList is the artifacts on a session's current branch, the last saved first.
type ArtifactList struct {
	Artifacts []Versions `json:"artifacts"`
}

// UnsentList is a session's messages left unsent, whole, as [Service.Unsent]
// returns them.
type UnsentList struct {
	Messages []Unsent `json:"messages"`
}

// Routes is the chat's HTTP API, which Mount adds to a group:
//
//   - GET /sessions lists the sessions, a [Listing];
//   - POST /sessions creates one, 201 with its [Summary];
//   - GET /sessions/{id} reads one, a [Thread];
//   - GET /sessions/{id}/unsent reads the messages the session's Summary
//     counts as unsent, whole, an [UnsentList], empty when it has none;
//   - PUT /sessions/{id}/settings stores the session's [Settings], 200 with
//     its Summary, refused while its answer runs or waits;
//   - GET /models lists the model aliases, a [ModelList];
//   - GET /skills lists the skills as they are now, and the faults met, a
//     [SkillList];
//   - POST /sessions/{id}/messages sends a [Message], 202 with the session's
//     Summary once its answer has started, or once the message waits for
//     the answer that runs, its body large enough for the media it may
//     carry, where every other body but an artifact's edit is at most 64
//     KiB, and refused with a 409 when four messages already wait;
//   - POST /sessions/{id}/continue continues an unfinished session, 202 as
//     a message is;
//   - POST /sessions/{id}/stop stops the session's running answer, 202 with
//     its Summary;
//   - POST /sessions/{id}/decisions sends [Decisions] on the calls the session
//     waits on, 202 with its Summary once its answer has resumed;
//   - GET /sessions/{id}/branches lists the session's branches, a
//     [BranchList];
//   - POST /sessions/{id}/move moves the session to the branch a [Move]
//     names, 200 with its Summary, refused unless its answer is done;
//   - POST /sessions/{id}/edits sends an [Edit] of a person's message from
//     where the message's answer began, 202 as a message is, refused unless
//     the session's answer is done;
//   - POST /sessions/{id}/forks copies the session's path up to the entry a
//     [Fork] names into a new session, 201 with the new session's Summary;
//   - DELETE /sessions/{id} deletes the session, 204, refused while its
//     answer runs;
//   - GET /sessions/{id}/rules lists the rules in force in the session's own
//     scope, a [RuleList];
//   - DELETE /sessions/{id}/rules/{rule} revokes one, 204, in any state of
//     the session;
//   - GET /sessions/{id}/artifacts lists the artifacts on the session's
//     current branch with their versions, an [ArtifactList];
//   - GET /sessions/{id}/entries/{entry}/parts/{index} sends the bytes of the
//     image or the clip at an index of the message or the output an entry
//     holds, on any branch;
//   - GET /sessions/{id}/entries/{entry}/artifacts/{index} sends the bytes of
//     the artifact at an index of those an output came with, on any branch;
//   - GET /sessions/{id}/entries/{entry}/artifacts/{index}/page sends the page
//     that shows that artifact, made as it is asked for, when its type has one;
//   - POST /sessions/{id}/entries/{entry}/artifacts/{index}/edits saves the
//     body, the UTF-8 bytes of a person's edit of that artifact, at most 500
//     kB and of any Content-Type, as its next version, 201 with a [Saved];
//   - POST /sessions/{id}/entries/{entry}/artifacts/{index}/copies saves that
//     artifact's bytes under the name a [Copy] gives, 201 with a Saved;
//   - GET /events is the stream of every session's events, each a
//     CloudEvents JSON document whose id is its cursor, resuming after the
//     Last-Event-ID a request carries, and delivering only the types its
//     type query parameters name, when it has any.
//
// The two routes that send stored bytes show PNG, JPEG, GIF, and WebP images and WAV
// and MP3 clips in the browser, and send anything else as a download under its
// name. A response has X-Content-Type-Options: nosniff and a
// Content-Security-Policy that sandboxes it, so nothing in it runs on the
// lab's origin. A clip's policy keeps its origin, so a browser plays its URL
// opened alone. A browser may keep a response privately for a year, as stored
// bytes never change. A clip answers range requests. With the artifact list,
// they answer an id of no session, an entry of another session, or an index of
// nothing with a 404, as they do bytes that are missing, which the problem
// says.
//
// A page is sent as HTML is, as a sandboxed download, and a browser keeps none.
// The same wrong ids and missing bytes are a 404, as is an artifact whose type
// has no page. A [PageError] is a 422 whose detail is its Reason, or a 500 when
// it is a Fault.
//
// A refused save is a problem whose type is its [SaveError]'s Type and whose
// detail is its Reason: a 409 for [SaveBusyType], [SaveStaleType],
// [SaveNotOnBranchType], and [SaveNameTakenType], a 422 for [SaveNameType],
// [SaveRefusedType], and [SaveNotTextType], a 413 for [SaveTooLargeType], a 404
// for [SaveMissingType], and a 500 for [SaveFaultType]. A stale edit's problem
// has the newest version too, an [Artifact], as its newest member.
//
// A cursor the stream refuses is a 400 problem of [UnknownCursorType]. The
// group needs an error writer whose matchers include [Problem].
type Routes struct {
	// Service is the chat the routes serve. It is required.
	Service *Service
	// Stream serves the events. It is required.
	Stream web.EventStream
}

// Mount adds the routes to g. It panics when Service is nil.
func (rt Routes) Mount(g *web.Group) {
	if rt.Service == nil {
		panic("chat: Routes.Mount requires a Service")
	}
	g.HandleErr(http.MethodGet, "/models", rt.models)
	g.HandleErr(http.MethodGet, "/skills", rt.skills)
	g.HandleErr(http.MethodGet, "/sessions", rt.list)
	g.HandleErr(http.MethodPost, "/sessions", rt.create)
	g.HandleErr(http.MethodGet, "/sessions/{id}", rt.read)
	g.HandleErr(http.MethodGet, "/sessions/{id}/unsent", rt.unsent)
	g.HandleErr(http.MethodPut, "/sessions/{id}/settings", rt.settings)
	g.HandleErr(http.MethodPost, "/sessions/{id}/messages", rt.send)
	g.HandleErr(http.MethodPost, "/sessions/{id}/continue", rt.resume)
	g.HandleErr(http.MethodPost, "/sessions/{id}/stop", rt.stop)
	g.HandleErr(http.MethodPost, "/sessions/{id}/decisions", rt.decide)
	g.HandleErr(http.MethodGet, "/sessions/{id}/branches", rt.branches)
	g.HandleErr(http.MethodPost, "/sessions/{id}/move", rt.move)
	g.HandleErr(http.MethodPost, "/sessions/{id}/edits", rt.edit)
	g.HandleErr(http.MethodPost, "/sessions/{id}/forks", rt.fork)
	g.HandleErr(http.MethodDelete, "/sessions/{id}", rt.remove)
	g.HandleErr(http.MethodGet, "/sessions/{id}/rules", rt.rules)
	g.HandleErr(http.MethodDelete, "/sessions/{id}/rules/{rule}", rt.revoke)
	g.HandleErr(http.MethodGet, "/sessions/{id}/artifacts", rt.artifacts)
	g.HandleErr(http.MethodGet, "/sessions/{id}/entries/{entry}/parts/{index}", file(rt.Service.Part, sendFile))
	g.HandleErr(http.MethodGet, "/sessions/{id}/entries/{entry}/artifacts/{index}", file(rt.Service.Artifact, sendFile))
	g.HandleErr(http.MethodGet, "/sessions/{id}/entries/{entry}/artifacts/{index}/page", file(rt.Service.Page, sendPage))
	g.HandleErr(http.MethodPost, "/sessions/{id}/entries/{entry}/artifacts/{index}/edits", rt.saveEdit)
	g.HandleErr(http.MethodPost, "/sessions/{id}/entries/{entry}/artifacts/{index}/copies", rt.saveCopy)
	g.HandleErr(http.MethodGet, "/events", rt.events)
}

var saveProblems = map[string]web.Problem{
	SaveBusyType:        {Status: http.StatusConflict, Title: "Session busy"},
	SaveStaleType:       {Status: http.StatusConflict, Title: "Newer version saved"},
	SaveNotOnBranchType: {Status: http.StatusConflict, Title: "Not on the current branch"},
	SaveNameTakenType:   {Status: http.StatusConflict, Title: "Name taken"},
	SaveNameType:        {Status: http.StatusUnprocessableEntity, Title: "Name not allowed"},
	SaveRefusedType:     {Status: http.StatusUnprocessableEntity, Title: "File refused"},
	SaveTooLargeType:    {Status: http.StatusRequestEntityTooLarge, Title: "File too large"},
	SaveNotTextType:     {Status: http.StatusUnprocessableEntity, Title: "Not UTF-8 text"},
	SaveMissingType:     {Status: http.StatusNotFound, Title: "File missing"},
	SaveFaultType:       {Status: http.StatusInternalServerError, Title: "Check failed"},
}

// Problem is the [web.ProblemMatcher] of the errors the routes return.
func Problem(err error) (web.Problem, bool) {
	if refused, ok := errors.AsType[*SaveError](err); ok {
		p := saveProblems[refused.Type]
		p.Type, p.Detail = refused.Type, refused.Reason
		if refused.Newest != nil {
			p.Extras = map[string]any{"newest": refused.Newest}
		}
		return p, true
	}
	if failed, ok := errors.AsType[*PageError](err); ok {
		status := http.StatusUnprocessableEntity
		if failed.Fault {
			status = http.StatusInternalServerError
		}
		return web.Problem{Status: status, Detail: failed.Reason}, true
	}
	status := 0
	switch {
	case errors.Is(err, store.ErrNotFound):
		return web.Problem{Status: http.StatusNotFound, Detail: "No session has that id."}, true
	case errors.Is(err, store.ErrInvalidName):
		return web.Problem{Status: http.StatusNotFound, Detail: "No session has that id."}, true
	case errors.Is(err, ErrUnknownRule):
		return web.Problem{Status: http.StatusNotFound, Detail: "No rule in force in the session's scope has that id."}, true
	case errors.Is(err, ErrUnknownCursor):
		return web.Problem{Type: UnknownCursorType, Title: "Unknown cursor", Status: http.StatusBadRequest, Detail: err.Error()}, true
	case errors.Is(err, ErrNoPart), errors.Is(err, ErrNoArtifact), errors.Is(err, ErrNoPage), errors.Is(err, ErrMissingFile):
		status = http.StatusNotFound
	case errors.Is(err, ErrTooLong):
		status = http.StatusRequestEntityTooLarge
	case errors.Is(err, ErrEmpty), errors.Is(err, ErrSkills), errors.Is(err, ErrMedia), errors.Is(err, ErrUnknownModel), errors.Is(err, ErrDecisions),
		errors.Is(err, ErrNotBranch), errors.Is(err, ErrNotMessage), errors.Is(err, ErrNotForkable), errors.Is(err, session.ErrUnknownEntry):
		status = http.StatusBadRequest
	case errors.Is(err, ErrRunning), errors.Is(err, ErrWaiting), errors.Is(err, ErrUnfinished), errors.Is(err, ErrFinished), errors.Is(err, ErrNotWaiting),
		errors.Is(err, ErrQueueFull), errors.Is(err, ErrCantEdit), errors.Is(err, session.ErrUnanswered):
		status = http.StatusConflict
	case errors.Is(err, ErrNoModel), errors.Is(err, ErrStopped):
		status = http.StatusServiceUnavailable
	default:
		return web.Problem{}, false
	}
	return web.Problem{Status: status, Detail: err.Error()}, true
}

func (rt Routes) models(w http.ResponseWriter, _ *http.Request) error {
	return web.WriteJSON(w, http.StatusOK, ModelList{Models: rt.Service.Aliases()})
}

func (rt Routes) skills(w http.ResponseWriter, r *http.Request) error {
	l, err := rt.Service.ListSkills(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, l)
}

func (rt Routes) list(w http.ResponseWriter, r *http.Request) error {
	l, err := rt.Service.List(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, l)
}

func (rt Routes) create(w http.ResponseWriter, r *http.Request) error {
	sum, err := rt.Service.Create(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusCreated, sum)
}

func (rt Routes) read(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	t, err := rt.Service.Read(r.Context(), id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, t)
}

func (rt Routes) unsent(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ms, err := rt.Service.Unsent(r.Context(), id)
	if err != nil {
		return err
	}
	if ms == nil {
		ms = []Unsent{}
	}
	return web.WriteJSON(w, http.StatusOK, UnsentList{Messages: ms})
}

func (rt Routes) settings(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	set, err := web.DecodeJSON[Settings](w, r, bodyLimit)
	if err != nil {
		return err
	}
	sum, err := rt.Service.SetSettings(r.Context(), id, set)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, sum)
}

func (rt Routes) send(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	m, err := web.DecodeJSON[Message](w, r, messageLimit)
	if err != nil {
		return err
	}
	sum, err := rt.Service.Send(r.Context(), id, m)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusAccepted, sum)
}

func (rt Routes) resume(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	sum, err := rt.Service.Continue(r.Context(), id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusAccepted, sum)
}

func (rt Routes) stop(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	sum, err := rt.Service.Stop(r.Context(), id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusAccepted, sum)
}

func (rt Routes) decide(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	d, err := web.DecodeJSON[Decisions](w, r, bodyLimit)
	if err != nil {
		return err
	}
	sum, err := rt.Service.Decide(r.Context(), id, d.Decisions)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusAccepted, sum)
}

func (rt Routes) branches(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	bs, err := rt.Service.Branches(r.Context(), id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, BranchList{Branches: bs})
}

func (rt Routes) move(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	m, err := web.DecodeJSON[Move](w, r, bodyLimit)
	if err != nil {
		return err
	}
	sum, err := rt.Service.Move(r.Context(), id, m)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, sum)
}

func (rt Routes) edit(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	e, err := web.DecodeJSON[Edit](w, r, bodyLimit)
	if err != nil {
		return err
	}
	sum, err := rt.Service.Edit(r.Context(), id, e)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusAccepted, sum)
}

func (rt Routes) fork(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	f, err := web.DecodeJSON[Fork](w, r, bodyLimit)
	if err != nil {
		return err
	}
	sum, err := rt.Service.Fork(r.Context(), id, f)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusCreated, sum)
}

func (rt Routes) remove(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	if err := rt.Service.Delete(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (rt Routes) rules(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	rs, err := rt.Service.SessionRules(r.Context(), id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, RuleList{Rules: rs})
}

func (rt Routes) revoke(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	rule, err := web.PathUUID(r, "rule")
	if err != nil {
		return err
	}
	if err := rt.Service.Revoke(r.Context(), id, rule); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (rt Routes) artifacts(w http.ResponseWriter, r *http.Request) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return store.ErrInvalidName
	}
	as, err := rt.Service.Artifacts(r.Context(), id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusOK, ArtifactList{Artifacts: as})
}

func file(
	open func(ctx context.Context, id, entry string, index int) (File, error),
	send func(w http.ResponseWriter, r *http.Request, f File) error,
) web.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, entry, index, err := fileAt(r)
		if err != nil {
			return err
		}
		f, err := open(r.Context(), id, entry, index)
		if err != nil {
			return err
		}
		return send(w, r, f)
	}
}

func fileAt(r *http.Request) (id, entry string, index int, err error) {
	if id, err = web.PathUUID(r, "id"); err != nil {
		return "", "", 0, store.ErrInvalidName
	}
	if index, err = strconv.Atoi(r.PathValue("index")); err != nil {
		index = -1
	}
	return id, r.PathValue("entry"), index, nil
}

func (rt Routes) saveEdit(w http.ResponseWriter, r *http.Request) error {
	id, entry, index, err := fileAt(r)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, editLimit+1))
	if err != nil {
		return &web.BodyError{Reason: err.Error()}
	}
	saved, err := rt.Service.SaveEdit(r.Context(), id, entry, index, data)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusCreated, saved)
}

func (rt Routes) saveCopy(w http.ResponseWriter, r *http.Request) error {
	id, entry, index, err := fileAt(r)
	if err != nil {
		return err
	}
	c, err := web.DecodeJSON[Copy](w, r, bodyLimit)
	if err != nil {
		return err
	}
	saved, err := rt.Service.SaveCopy(r.Context(), id, entry, index, c)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, http.StatusCreated, saved)
}

func (rt Routes) events(w http.ResponseWriter, r *http.Request) error {
	after := r.Header.Get("Last-Event-ID")
	if after != "" {
		if _, ok := rt.Service.feed.parse(after); !ok {
			return ErrUnknownCursor
		}
	}
	types := r.URL.Query()["type"]
	return rt.Stream.Serve(w, r, func(ctx context.Context, s *web.EventSender) error {
		_ = rt.Service.Follow(ctx, after, func(e Event) error {
			if len(types) > 0 && !slices.Contains(types, e.Type) {
				return nil
			}
			return s.Send(sse.Event{ID: e.Cursor, Data: e.Document})
		})
		return nil
	})
}
