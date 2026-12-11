package media

import (
	"encoding/binary"

	"github.com/standards-lab/docproc/audio"
	"github.com/standards-lab/go-ai/protocol"
)

const (
	formatPCM   = 1
	sampleBytes = 2
)

func speechOf(clip protocol.InputAudio) (pcm []byte, ok bool) {
	b := clip.Data
	if clip.Format != protocol.AudioFormatWAV || len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, false
	}
	b = b[12:]
	speech := false
	for len(b) >= 8 {
		id, size := string(b[:4]), int64(binary.LittleEndian.Uint32(b[4:]))
		b = b[8:]
		held := int64(len(b))
		switch {
		case id == "data":
			if size > 0 {
				held = min(held, size)
			}
			return b[:held/sampleBytes*sampleBytes], speech
		case size > held:
			return nil, false
		case id == "fmt ":
			speech = isSpeech(b[:size])
		}
		b = b[min(size+size%2, held):]
	}
	return nil, false
}

func isSpeech(format []byte) bool {
	u16, u32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	return len(format) >= 16 &&
		u16(format) == formatPCM && u16(format[2:]) == 1 && u32(format[4:]) == audio.SampleRate &&
		u16(format[14:]) == 8*sampleBytes
}
