// Audio for the chat view's cases: a WAV of any rate and channels, made here or in the page, where
// a large one is; the sent clip read back, its header and the level of a tone in it; the files under
// media/, which ffmpeg 9.1 made; an MP3 that states no length, joined from two of them; and what the
// thread shows of each clip. tone.mp3 is one second of a 440 Hz tone at 44.1 kHz; silent.webm is a
// fifth of a second of gray VP8 video with no audio track; and recorded.webm, one second of that
// tone, and unstated.webm, 303 seconds of silence, are Opus written to a pipe, so their headers state
// no duration, as a browser's own recording's doesn't. quiet-frame.mp3 and loud-frame.mp3 are each
// the ninth frame of a second of 8 kHz mono, MPEG-2.5 Layer III with no bit reservoir and no length
// header: silence at 8 kbps, 72 bytes, and white noise at 64 kbps, 576 bytes. A frame holds 72 ms.

import { readFileSync } from "node:fs";

import type { Page } from "@standards-lab/web-tooling/browser.js";

import type { Attached } from "./images.ts";

/** What a WAV holds: each channel's tones, each its frequency in hertz and its peak, from 0 to 1,
 * for `seconds` at `rate` samples a second, 16 bits each. */
export interface Sound {
  seconds: number;
  rate: number;
  channels: readonly (readonly (readonly [hertz: number, peak: number])[])[];
}

/** A WAV of `sound`, with a plain 44-byte header. It reads nothing outside itself, so a page runs its
 * source too. */
export function wav(sound: Sound): Uint8Array<ArrayBuffer> {
  const { seconds, rate, channels } = sound;
  const frames = Math.round(seconds * rate);
  const frame = 2 * channels.length;
  const view = new DataView(new ArrayBuffer(44 + frames * frame));
  const words = { 0: 0x52494646, 8: 0x57415645, 12: 0x666d7420, 36: 0x64617461 };
  for (const [at, word] of Object.entries(words)) view.setUint32(Number(at), word);
  view.setUint32(4, 36 + frames * frame, true);
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, channels.length, true);
  view.setUint32(24, rate, true);
  view.setUint32(28, rate * frame, true);
  view.setUint16(32, frame, true);
  view.setUint16(34, 16, true);
  view.setUint32(40, frames * frame, true);
  const samples = new Int16Array(view.buffer, 44);
  channels.forEach((tones, channel) => {
    for (const [hertz, peak] of tones) {
      for (let i = 0; i < frames; i += 1) {
        samples[i * channels.length + channel] +=
          32767 * peak * Math.sin((2 * Math.PI * hertz * i) / rate);
      }
    }
  });
  return new Uint8Array(view.buffer);
}

/** A 440 Hz tone in the one form the service takes, 16 kHz mono 16-bit, `seconds` long. */
export const clip = (seconds: number): Uint8Array<ArrayBuffer> =>
  wav({ seconds, rate: 16000, channels: [[[440, 0.4]]] });

/** `bytes` as a base64 data URL of `type`, a WAV's unset. */
export const dataURLOf = (bytes: Uint8Array, type = "audio/wav"): string =>
  `data:${type};base64,${Buffer.from(bytes).toString("base64")}`;

/** The file `name` under media/ as a base64 data URL of `type`. */
export const mediaURL = (name: string, type: string): string =>
  dataURLOf(readFileSync(new URL(`media/${name}`, import.meta.url)), type);

/** An MP3 that states no length, joined in the page: an ID3 tag, 50 quiet frames, then loud frames
 * to `seconds`, or quiet frames alone with `quiet`. The browser estimates its length from its first
 * frames' bit rate, as 8 kbps where the loud frames run at 64. */
export const unstatedMP3 = (name: string, seconds: number, quiet = false): Attached => {
  const frames = Math.round(seconds / 0.072);
  const tag = new Uint8Array(110);
  tag.set([0x49, 0x44, 0x33, 4, 0, 0, 0, 0, 0, 100]);
  const [still, loud] = [
    mediaURL("quiet-frame.mp3", "audio/mpeg"),
    mediaURL("loud-frame.mp3", "audio/mpeg"),
  ];
  return {
    name,
    type: "audio/mpeg",
    parts: quiet
      ? [
          [dataURLOf(tag, "audio/mpeg"), 1],
          [still, frames],
        ]
      : [
          [dataURLOf(tag, "audio/mpeg"), 1],
          [still, 50],
          [loud, frames - 50],
        ],
  };
};

/** A sent clip, read back: its header's fields, the size of its file past the header, and its
 * samples. */
export interface SentClip {
  head: Record<string, string | number>;
  held: number;
  samples: Int16Array;
}

/** Reads the clip a message's data URL carries. */
export function sentClip(url: string): SentClip {
  const bytes = Buffer.from(url.slice("data:audio/wav;base64,".length), "base64");
  const tag = (at: number) => bytes.toString("latin1", at, at + 4);
  return {
    head: {
      start: url.slice(0, "data:audio/wav;base64,".length),
      riff: tag(0),
      size: bytes.readUInt32LE(4),
      wave: tag(8),
      fmt: tag(12),
      fmtSize: bytes.readUInt32LE(16),
      encoding: bytes.readUInt16LE(20),
      channels: bytes.readUInt16LE(22),
      rate: bytes.readUInt32LE(24),
      byteRate: bytes.readUInt32LE(28),
      frame: bytes.readUInt16LE(32),
      bits: bytes.readUInt16LE(34),
      data: tag(36),
      dataSize: bytes.readUInt32LE(40),
    },
    held: bytes.length - 44,
    samples: Int16Array.from({ length: (bytes.length - 44) >> 1 }, (_, i) =>
      bytes.readInt16LE(44 + 2 * i),
    ),
  };
}

/** The header of a clip that holds `samples` samples, as sentClip reads it. */
export const clipHead = (samples: number): SentClip["head"] => ({
  start: "data:audio/wav;base64,",
  riff: "RIFF",
  size: 36 + 2 * samples,
  wave: "WAVE",
  fmt: "fmt ",
  fmtSize: 16,
  encoding: 1,
  channels: 1,
  rate: 16000,
  byteRate: 32000,
  frame: 2,
  bits: 16,
  data: "data",
  dataSize: 2 * samples,
});

/** The peak, from 0 to 1, of the tone of `hertz` in a 16 kHz clip's `samples`. */
export function peakAt(samples: Int16Array, hertz: number): number {
  let [cosine, sine] = [0, 0];
  samples.forEach((sample, i) => {
    const angle = (2 * Math.PI * hertz * i) / 16000;
    cosine += sample * Math.cos(angle);
    sine += sample * Math.sin(angle);
  });
  return (2 * Math.hypot(cosine, sine)) / samples.length / 32768;
}

/** A clip the thread shows: its source, its accessible name, and its caption. */
export interface ShownClip {
  src: string;
  name: string;
  caption: string;
}

/** The thread's clips, in order. */
export const threadClips = (page: Page): Promise<ShownClip[]> =>
  page.evaluate(
    `[...document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll("figure:has(audio)")].map((figure) => ({
      src: figure.querySelector("audio").getAttribute("src"),
      name: figure.querySelector("audio").getAttribute("aria-label"),
      caption: figure.querySelector("figcaption").textContent,
    }))`,
  );
