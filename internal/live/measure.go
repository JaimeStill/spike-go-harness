package live

import (
	"bytes"
	"io"
	"mime"
	"sync"
	"time"

	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/protocol"
)

type measuredBody struct {
	io.ReadCloser
	start         time.Time
	format        format.Format
	contentType   string
	record        Record
	save          func(Record)
	wait, silence time.Duration
	reply         bytes.Buffer
	once          sync.Once
}

func (b *measuredBody) Read(p []byte) (int, error) {
	start := time.Now()
	n, err := b.ReadCloser.Read(p)
	end := time.Now()
	b.wait += end.Sub(start)
	b.silence = max(b.silence, b.wait)
	if n > 0 {
		b.wait = 0
		b.reply.Write(p[:n])
	}
	b.record.TotalMS = milliseconds(end.Sub(b.start))
	return n, err
}

func (b *measuredBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(func() {
		b.record.SilenceMS = milliseconds(b.silence)
		b.record.Tokens = countTokens(b.format, b.contentType, &b.reply)
		b.save(b.record)
	})
	return err
}

func countTokens(f format.Format, contentType string, reply *bytes.Buffer) *Tokens {
	if media, _, _ := mime.ParseMediaType(contentType); media == "application/json" {
		resp, _ := f.DecodeResponse(reply.Bytes())
		return tokensOf(resp)
	}
	events, decoder := f.EventStream().NewReader(reply), f.NewStreamDecoder()
	for {
		e, err := events.Next()
		if err != nil {
			made, _ := decoder.End()
			return reported(made)
		}
		made, err := decoder.Decode(e)
		if tokens := reported(made); tokens != nil || err != nil {
			return tokens
		}
	}
}

func reported(events []protocol.Event) *Tokens {
	for _, e := range events {
		var resp *protocol.Response
		switch e := e.(type) {
		case protocol.ResponseCompleted:
			resp = e.Response
		case protocol.ResponseIncomplete:
			resp = e.Response
		case protocol.ResponseFailed:
			resp = e.Response
		}
		if tokens := tokensOf(resp); tokens != nil {
			return tokens
		}
	}
	return nil
}

func tokensOf(resp *protocol.Response) *Tokens {
	if resp == nil || resp.Usage == (protocol.Usage{}) {
		return nil
	}
	return &Tokens{
		Input:     resp.Usage.InputTokens,
		Cached:    resp.Usage.InputTokensDetails.CachedTokens,
		Output:    resp.Usage.OutputTokens,
		Reasoning: resp.Usage.OutputTokensDetails.ReasoningTokens,
	}
}
