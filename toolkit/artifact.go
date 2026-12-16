package toolkit

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	mostSaved = 32 << 20
	mostNames = 20
)

var typesByExtension = map[string]string{
	".avif":     "image/avif",
	".bmp":      "image/bmp",
	".css":      "text/css",
	".csv":      "text/csv",
	".docx":     "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".epub":     "application/epub+zip",
	".flac":     "audio/flac",
	".gif":      "image/gif",
	".gz":       "application/gzip",
	".htm":      "text/html",
	".html":     "text/html",
	".ics":      "text/calendar",
	".jpeg":     "image/jpeg",
	".jpg":      "image/jpeg",
	".js":       "text/javascript",
	".json":     "application/json",
	".m4a":      "audio/mp4",
	".markdown": "text/markdown",
	".md":       "text/markdown",
	".mjs":      "text/javascript",
	".mp3":      "audio/mpeg",
	".mp4":      "video/mp4",
	".odp":      "application/vnd.oasis.opendocument.presentation",
	".ods":      "application/vnd.oasis.opendocument.spreadsheet",
	".odt":      "application/vnd.oasis.opendocument.text",
	".ogg":      "audio/ogg",
	".opus":     "audio/ogg",
	".pdf":      "application/pdf",
	".png":      "image/png",
	".pptx":     "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".rtf":      "application/rtf",
	".sql":      "application/sql",
	".svg":      "image/svg+xml",
	".toml":     "application/toml",
	".tsv":      "text/tab-separated-values",
	".txt":      "text/plain",
	".webm":     "video/webm",
	".webp":     "image/webp",
	".xlsx":     "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".xml":      "application/xml",
	".yaml":     "application/yaml",
	".yml":      "application/yaml",
	".zip":      "application/zip",
}

// Artifacts returns the two artifact tools, with which a model works on a file over several turns:
// save_artifact, which saves a file as the next version of a named artifact, by the types the host registers,
// and restore_artifact, which writes a version back into the session's space. They are apart from Files, so a
// host chooses them. Both declare that they are confined, and save_artifact that it is replay-safe too. Each
// panics when its Call has no Scratch, and restore_artifact when it has no Artifacts.
//
// # Saving
//
// save_artifact takes a path as the file tools do, under the same permissions and with the same rules for a
// path that Files describes, and names it as its key. It may save any file that fs_read may read, and
// returns the file as the one tool.Artifact of its Result, which the agent stores and tells the model of.
// The agent also checks the name and the media type, as session.Artifact describes them.
//
// The name is the path's last one unless the model gives another. The media type is settled as
// artifact.Types.MediaType describes, from the one the model gives, the artifact's name, and then the file's.
// When neither the model nor a registered suffix decides, it is that of the file's extension, in any case, from
// a list of this package's own that is the same on every machine, such as text/markdown for .md. For any other
// extension it is found from the file's first bytes. Neither has a charset.
//
// A file of more than 32 MiB is refused before it is read, and one whose size or modification time changes
// while it is read is refused too. The call holds the file once in memory.
//
// It changes no file, and its one effect is the version that the agent stores with the call's output. A
// call that was cut off has stored neither, so a rerun makes the only version, of the file as it is then.
//
// # Types
//
// The description of save_artifact's media_type argument gives the model each registered type that has a Create:
// its media type, its suffix, and that line. A file whose media type matches a registered one, however it was
// found, is checked on each save. A refusal saves nothing, and the model reads why. A note is the Result's one
// part, which the agent's line about the version follows, and the file is saved all the same. A Check's panic is
// the tool's own.
//
// With the zero artifact.Types, or for a file of no registered type, the file is saved unchecked. A host that
// registers no types gets no note of what a page loads from outside its file, and its model isn't told that a
// page must hold everything it needs: artifact.HTML, artifact.XHTML, and artifact.SVG do both.
//
// # Restoring
//
// restore_artifact takes the artifact's name and a version, the newest unless the model gives one, and
// writes its bytes to the file of that name at the top of the session's space, never in another Write place.
// It names its name argument as its key, since the name is both the artifact and the file that a call
// reaches. The bytes are streamed, and the file is replaced as fs_write replaces one, which "Writing" in
// Files describes, once all of them are there. A link, a directory, or a special file of that name is left
// alone, and the call fails. Where the filesystem ignores case, names that differ only in case are one
// file, and the newer restore replaces the older one's.
//
// It isn't replay-safe, since the file it wrote may have changed again before the rerun.
func (t *Toolkit) Artifacts(types artifact.Types) tool.List {
	return tool.List{t.saveTool(types), t.restoreTool()}
}

type saveArguments struct {
	located
	Name      string `json:"name,omitzero"`
	MediaType string `json:"media_type,omitzero"`
}

func (t *Toolkit) saveTool(types artifact.Types) tool.Tool {
	description := "Saves a copy of a file as an artifact, a named file that the session keeps apart from your space. " +
		"To work on one over several turns: write the file, save it, change the file, and save it again. " +
		"Saving under the same name again makes the next version, and the earlier versions stay as they were. " +
		"It takes a file of at most 32 MiB."
	mediaType := "The file's media type, such as text/markdown. Omit to have it found from the file."
	if listed := createLines(types); listed != "" {
		description += " Before you make a file of a type that media_type lists, read what it says of that type."
		mediaType += " These types have rules of their own, and a file or a name that ends as shown is of that type:" + listed
	}
	quoted, err := jsontext.AppendQuote(nil, mediaType)
	if err != nil {
		panic(fmt.Sprintf("toolkit: the types' lines aren't valid JSON text: %v", err))
	}
	return defineResult(t, "save", tool.Tool{
		Name:        "save_artifact",
		Description: description,
		Parameters: jsontext.Value(`{"type":"object","properties":{"path":` + pathSchema + `,` +
			`"name":{"type":"string","description":"The artifact's name, a plain file name such as report.md. Omit to use the file's own name."},` +
			`"media_type":{"type":"string","description":` + string(quoted) + `}},` +
			`"required":["path"],"additionalProperties":false}`),
		Facts: tool.Facts{Confined: true, ReplaySafe: true},
	}, func(ctx context.Context, s *scope, a saveArguments) (tool.Result, error) {
		return save(ctx, s, types, a)
	})
}

func createLines(types artifact.Types) string {
	var b strings.Builder
	for _, t := range types.All() {
		if t.Create == "" {
			continue
		}
		b.WriteString("\n- " + t.Media)
		if t.Suffix != "" {
			b.WriteString(" (" + t.Suffix + ")")
		}
		b.WriteString(": " + t.Create)
	}
	return b.String()
}

func save(ctx context.Context, s *scope, types artifact.Types, a saveArguments) (tool.Result, error) {
	found, f, err := s.openFile(ctx, a.Path)
	if err != nil {
		return tool.Result{}, err
	}
	defer found.close()
	defer func() { _ = f.Close() }()

	before := found.info
	if before.Size() > mostSaved {
		return tool.Result{}, fmt.Errorf("it holds %d bytes, more than the %d (32 MiB) that save_artifact takes", before.Size(), mostSaved)
	}
	data := make([]byte, before.Size()+1)
	n, err := io.ReadFull(f, data)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return tool.Result{}, cause(err)
	}
	now, statErr := f.Stat()
	if statErr != nil {
		return tool.Result{}, cause(statErr)
	}
	if err == nil || written(before, now) {
		return tool.Result{}, errors.New("it changed while it was being read, so it wasn't saved; try again once nothing is writing to it")
	}
	data = data[:n]
	name := cmp.Or(a.Name, filepath.Base(a.Path))
	kind := types.MediaType(a.MediaType, name, a.Path)
	if kind == "" {
		kind = typeOf(a.Path, data)
	}
	result := tool.Result{Artifacts: []tool.Artifact{{Name: name, Type: kind, Data: data}}}
	registered, ok := types.Match(kind)
	if !ok || registered.Check == nil {
		return result, nil
	}
	note, err := registered.Check(data)
	if err != nil {
		return tool.Result{}, fmt.Errorf("it was refused as %s, so nothing was saved: %v", registered.Media, err)
	}
	if note != "" {
		text, _ := filetext.Valid([]byte(note))
		result.Parts = tool.Text(text).Parts
	}
	return result, nil
}

func typeOf(path string, data []byte) string {
	if kind, ok := typesByExtension[strings.ToLower(filepath.Ext(path))]; ok {
		return kind
	}
	return mediaType(data)
}

type restoreArguments struct {
	Name    string `json:"name"`
	Version *int   `json:"version,omitzero"`
}

func (a *restoreArguments) target() string { return filetext.Label(a.Name) }

func (a *restoreArguments) check(string) error {
	if a.Name == "" {
		return errors.New("name is missing")
	}
	if a.Version != nil && *a.Version < 1 {
		return errors.New("version is less than 1, the first version; omit it for the newest")
	}
	return nil
}

func (t *Toolkit) restoreTool() tool.Tool {
	return define(t, "restore", tool.Tool{
		Name: "restore_artifact",
		Description: "Writes a saved artifact into your space, the session's own directory, as a file of the same name. " +
			"Use it when your space doesn't have the file or has the wrong version of it, or when the person has saved a newer version; " +
			"otherwise go on with the file you have. " +
			"It replaces a file of that name, and changes to it that you haven't saved are lost. " +
			"Every saved version stays: to keep new changes, save the file again with save_artifact.",
		Parameters: jsontext.Value(`{"type":"object","properties":{` +
			`"name":{"type":"string","description":"The artifact's name, exactly as it was saved. A wrong name returns the names there are."},` +
			`"version":{"type":"integer","minimum":1,"description":"The version to restore, counted from 1. Omit for the newest."}},` +
			`"required":["name"],"additionalProperties":false}`),
		Key:   "name",
		Facts: tool.Facts{Confined: true},
	}, restore)
}

func restore(ctx context.Context, s *scope, a restoreArguments) (string, error) {
	if s.saved == nil {
		panic("toolkit: restore_artifact requires Call.Artifacts")
	}
	wanted, newest, err := choose(s.saved.List(), a)
	if err != nil {
		return "", err
	}
	found, err := s.find(ctx, wanted.Name, false)
	if err != nil {
		return "", err
	}
	defer found.close()
	if err := found.replaceable(); err != nil {
		return "", fmt.Errorf("%w; move or delete it first", err)
	}
	body, err := s.saved.Open(ctx, wanted.Name, wanted.Version)
	if errors.Is(err, tool.ErrMissingBytes) {
		return "", fmt.Errorf("the bytes of version %d are missing from the session's store, so that version can't be restored", wanted.Version)
	}
	if err != nil {
		return "", fmt.Errorf("version %d can't be opened: %w", wanted.Version, err)
	}
	defer func() { _ = body.Close() }()
	if err := found.replace(ctx, &whole{from: body, left: wanted.Size}); err != nil {
		return "", err
	}
	did := ""
	if found.info != nil {
		did = ", replacing the file that was there"
	}
	return fmt.Sprintf("restored version %d of %d to %s, %d bytes%s", wanted.Version, newest, filetext.Label(s.show(found.path)), wanted.Size, did), nil
}

func choose(saved []tool.ArtifactVersion, a restoreArguments) (wanted tool.ArtifactVersion, newest int, err error) {
	for _, v := range saved {
		if v.Name != a.Name {
			continue
		}
		newest = v.Version
		if a.Version == nil || v.Version == *a.Version {
			wanted = v
		}
	}
	switch {
	case newest == 0:
		return wanted, 0, unknownName(saved)
	case wanted.Version == 0 && newest == 1:
		return wanted, 0, fmt.Errorf("it has no version %d, only version 1", *a.Version)
	case wanted.Version == 0:
		return wanted, 0, fmt.Errorf("it has no version %d; its versions are 1 to %d", *a.Version, newest)
	}
	return wanted, newest, nil
}

func unknownName(saved []tool.ArtifactVersion) error {
	if len(saved) == 0 {
		return errors.New("no artifact has been saved in this session")
	}
	seen := map[string]bool{}
	var names []string
	for _, v := range slices.Backward(saved) {
		if name := v.Name; !seen[name] {
			seen[name] = true
			if len(names) < mostNames {
				names = append(names, strconv.Quote(name))
			}
		}
	}
	listed := strings.Join(names, ", ")
	if len(seen) > len(names) {
		return fmt.Errorf("there is no artifact of that name; of the %d there are, the last %d saved are %s", len(seen), len(names), listed)
	}
	return fmt.Errorf("there is no artifact of that name; there are %s", listed)
}

type whole struct {
	from io.Reader
	left int64
}

func (w *whole) Read(p []byte) (int, error) {
	n, err := w.from.Read(p)
	w.left -= int64(n)
	if w.left < 0 || w.left > 0 && errors.Is(err, io.EOF) {
		return n, errors.New("the store's copy isn't the size that was saved, so it wasn't restored")
	}
	return n, err
}
