// Package integration is media's live tier: tests behind the integration build tag that give a text-only
// agent images and audio clips, with media's hook and tools over the model gateway's vision and audio
// aliases. `mise run integration media` runs them, by hand only; the check vets, fixes, and lints them and
// never runs them.
//
// The key and the skips are those of [github.com/JaimeStill/spike-go-harness/integration], with
// AI_VISION_BASE_URL and AI_AUDIO_BASE_URL beside AI_AGENT_BASE_URL. Every request goes through
// [github.com/JaimeStill/spike-go-harness/internal/live], with the same results in .agent/state, and the
// first reply from Azure on any of the three aliases stops the run. No scenario uses the frontier alias.
//
// Each scenario runs five times over Chat Completions, named as TestAWordInAnImage/run1, so go test's -run
// selects one scenario or run. The images are PNGs of one word that the test draws, and each run draws
// another word. The clips are read from the testdata of the go-ai and docproc modules, whose READMEs give
// their sources and licenses: go-ai's phrase.wav, 6 s, and docproc's speech-noise.wav, 75 s.
//
// A run fails on what the harness guarantees: each image and clip is handed over once, no request to the
// agent's model carries either, every call has one output, and the answer ends. Whether the model was right
// is only logged, as the scenario's result, with each handoff's wait, what vision and audio said, every
// request to them, and the agent's model calls and tokens. An answer is right when it names the word or
// the code it was asked for. The long clip is judged by its transcript, which is right when at most a
// tenth of its words are wrong.
//
// What a model sees goes to its server, so fs_view is restricted from every file but those in its session's
// space. Before any test runs, it must show an image there and none from the temporary directory.
//
// The -standin flag answers the three aliases from scripted loopback servers instead, whatever the
// variables hold, with results of its own that it removes. Every run must then be right.
package integration
