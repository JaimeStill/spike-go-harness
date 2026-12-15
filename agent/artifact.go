package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type artifacts struct {
	session *session.Session
	held    []session.ArtifactVersion
}

func (a artifacts) List() []tool.ArtifactVersion {
	listed := make([]tool.ArtifactVersion, len(a.held))
	for i, v := range a.held {
		listed[i] = tool.ArtifactVersion{Name: v.Name, Version: v.Version, Type: v.Type, Size: v.Size}
	}
	return listed
}

func (a artifacts) Open(ctx context.Context, name string, version int) (io.ReadCloser, error) {
	at := slices.IndexFunc(a.held, func(v session.ArtifactVersion) bool { return v.Name == name && v.Version == version })
	if at < 0 {
		return nil, fmt.Errorf("there is no version %d of artifact %q", version, name)
	}
	body, err := a.session.OpenArtifact(ctx, a.held[at].Entry, a.held[at].Index)
	if errors.Is(err, session.ErrMissingBytes) {
		return nil, fmt.Errorf("version %d of artifact %q: %w: %w", version, name, tool.ErrMissingBytes, err)
	}
	if err != nil {
		return nil, fmt.Errorf("version %d of artifact %q: %w", version, name, err)
	}
	return body, nil
}

func (c *cycle) tellOfArtifacts(out protocol.FunctionCallOutput, saving []session.Artifact) protocol.FunctionCallOutput {
	for i, v := range lastArtifacts(append(slices.Clip(c.items), session.Entry{Data: session.Item{Artifacts: saving}}), len(saving)) {
		line := fmt.Sprintf("[artifact %s saved as version %d, %s, %s]", v.Name, v.Version, v.Type, artifactSize(len(saving[i].Data)))
		out.OutputParts = append(out.OutputParts, protocol.InputText{Text: line})
	}
	return out
}

func (c *cycle) announceArtifacts(ctx context.Context, saved int) error {
	for _, v := range lastArtifacts(c.items, saved) {
		if err := c.stream.emit(ctx, ArtifactSaved{Artifact: v}); err != nil {
			return err
		}
	}
	return nil
}

func lastArtifacts(items []session.Entry, n int) []session.ArtifactVersion {
	if n == 0 {
		return nil
	}
	held := session.Artifacts(items)
	return held[len(held)-n:]
}

func artifactSize(n int) string {
	switch {
	case n < 1_000:
		return fmt.Sprintf("%d bytes", n)
	case n < 1_000_000:
		return fmt.Sprintf("%d KB", n/1_000)
	default:
		return fmt.Sprintf("%d MB", n/1_000_000)
	}
}
