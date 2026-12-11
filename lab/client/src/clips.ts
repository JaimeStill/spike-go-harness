// An audio file as the clip a message carries, the one form the service takes: a WAV of a 44-byte
// header, then at most five minutes of 16 kHz mono 16-bit PCM. A file already in that form goes as
// it is, byte for byte. Any other is decoded, resampled, and mixed down by the browser's Web Audio,
// off the page's thread. A file holds no sound when it is empty, a WAV too short to hold a sample,
// a video with no audio, or audio that decodes to no samples; any other file that fails to decode
// can't be decoded as audio. A file's duration is read from a media element before it is decoded,
// so one stated to run a second or more past the limit is refused with none of its samples held;
// that second is room for an encoder's padding, and the samples decoded settle the rest. A stream
// that states no duration, as a browser's own recording doesn't, gives it once the element seeks
// past its end. An MPEG audio file with no length header, such as an MP3 without a Xing, Info, or
// VBRI frame, has its duration estimated from its first frames' bit rate. MPEG audio's bit rates
// span at most 20 to 1, so only an estimate of 20 times the limit refuses it undecoded. Otherwise
// it is first measured in parts of 256 KiB, each decoded and let go before the next, until it is
// all counted or runs past the limit and its second. A part decodes to at most 48 MiB of samples at
// its own rate and 32 MiB at 16 kHz, since MPEG audio carries at least 1,000 bytes a second of at
// most 24 kHz stereo. A part that fails to decode counts as the longest audio its bytes could hold
// at that lowest rate, so a short last part adds next to nothing. Only a file measured within the
// limit is decoded whole, so it holds about what any other 5 minutes does, give or take the frame a
// part may drop at its edge.
// See ../../chat/media.go

/** The media type a clip is sent as. */
export const CLIP_TYPE = "audio/wav";

/** The longest clip a message carries, in seconds: 5 minutes. */
export const MAX_CLIP_SECONDS = 300;

const RATE = 16000;
const HEAD_BYTES = 44;
const SAMPLE_BYTES = 2;
const ESTIMATE_RATIO = 20;
const PART_BYTES = 256 * 1024;
const LEAST_BYTES_PER_SECOND = 1000;

const wavHead = (held: number): Uint8Array<ArrayBuffer> => {
  const view = new DataView(new ArrayBuffer(HEAD_BYTES));
  const tag = (at: number, text: string) =>
    [...text].forEach((c, i) => view.setUint8(at + i, c.charCodeAt(0)));
  tag(0, "RIFF");
  view.setUint32(4, HEAD_BYTES - 8 + held, true);
  tag(8, "WAVEfmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, RATE, true);
  view.setUint32(28, RATE * SAMPLE_BYTES, true);
  view.setUint16(32, SAMPLE_BYTES, true);
  view.setUint16(34, 8 * SAMPLE_BYTES, true);
  tag(36, "data");
  view.setUint32(40, held, true);
  return new Uint8Array(view.buffer);
};

const isClip = (head: Uint8Array, size: number): boolean => {
  const held = size - HEAD_BYTES;
  return held % SAMPLE_BYTES === 0 && wavHead(held).every((byte, i) => byte === head[i]);
};

const isWAV = (head: Uint8Array): boolean =>
  String.fromCharCode(...head.subarray(0, 4)) === "RIFF" &&
  String.fromCharCode(...head.subarray(8, 12)) === "WAVE";

const unreadable = (file: File, cause: unknown): Error =>
  new Error(`${file.name} can't be read.`, { cause });

const tooLong = (file: File): Error => new Error(`${file.name} is longer than 5 minutes.`);

const silent = (file: File): Error => new Error(`${file.name} holds no sound.`);

const undecodable = (file: File, cause?: unknown): Error =>
  new Error(`${file.name} can't be decoded as audio.`, { cause });

const read = (file: File, part: Blob = file): Promise<ArrayBuffer> =>
  part.arrayBuffer().catch((cause: unknown) => {
    throw unreadable(file, cause);
  });

const settles = (media: HTMLMediaElement, ...events: string[]): Promise<boolean> =>
  new Promise((resolve) => {
    for (const event of events) {
      media.addEventListener(event, () => resolve(true), { once: true });
    }
    media.addEventListener("error", () => resolve(false), { once: true });
  });

const probe = async (file: File): Promise<{ seconds: number; pictures: boolean }> => {
  const media = document.createElement("video");
  const url = URL.createObjectURL(file);
  try {
    media.preload = "metadata";
    media.src = url;
    if (!(await settles(media, "loadedmetadata"))) throw undecodable(file, media.error);
    if (media.duration === Infinity) {
      media.currentTime = Number.MAX_SAFE_INTEGER;
      await settles(media, "durationchange", "seeked");
    }
    return { seconds: media.duration, pictures: media.videoWidth > 0 };
  } finally {
    media.removeAttribute("src");
    media.load();
    URL.revokeObjectURL(url);
  }
};

const estimated = async (file: File): Promise<boolean> => {
  const tag = new Uint8Array(await read(file, file.slice(0, 10)));
  let at = 0;
  if (String.fromCharCode(...tag.subarray(0, 3)) === "ID3") {
    const size = tag.subarray(6, 10).reduce((sum, byte) => (sum << 7) | (byte & 0x7f), 0);
    at = 10 + size + ((tag[5] ?? 0) & 0x10 ? 10 : 0);
  }
  const frame = new Uint8Array(await read(file, file.slice(at, at + 40)));
  const synced = frame[0] === 0xff && ((frame[1] ?? 0) & 0xe6) > 0xe0;
  return synced && !/Xing|Info|VBRI/.test(String.fromCharCode(...frame));
};

const measured = async (file: File, signal?: AbortSignal): Promise<number> => {
  let samples = 0;
  for (let at = 0; at < file.size && samples <= (MAX_CLIP_SECONDS + 1) * RATE; at += PART_BYTES) {
    const part = await read(file, file.slice(at, at + PART_BYTES));
    const longest = Math.ceil((part.byteLength / LEAST_BYTES_PER_SECOND) * RATE);
    samples += await new OfflineAudioContext(1, 1, RATE).decodeAudioData(part).then(
      (sound) => sound.length,
      () => longest,
    );
    signal?.throwIfAborted();
  }
  return samples;
};

const mixedDown = async (sound: AudioBuffer): Promise<Float32Array> => {
  const mix = new OfflineAudioContext(1, sound.length, RATE);
  const source = new AudioBufferSourceNode(mix, { buffer: sound });
  source.connect(mix.destination);
  source.start();
  return (await mix.startRendering()).getChannelData(0);
};

const pcm = (samples: Float32Array): ArrayBuffer => {
  const view = new DataView(new ArrayBuffer(samples.length * SAMPLE_BYTES));
  samples.forEach((sample, i) => {
    const level = Math.max(-0x8000, Math.min(0x7fff, Math.round(sample * 0x8000)));
    view.setInt16(i * SAMPLE_BYTES, level, true);
  });
  return view.buffer;
};

/** `file`, an audio file, as the clip the service takes, under its own name; a file already in that
 * form keeps its bytes. Rejects naming the file, with the reason, when it can't be read or decoded,
 * holds no sound, or is longer than five minutes, and with `signal`'s reason once it aborts. */
export async function toClip(file: File, signal?: AbortSignal): Promise<File> {
  const head = new Uint8Array(await read(file, file.slice(0, HEAD_BYTES)));
  if (file.size === 0 || (file.size <= HEAD_BYTES && isWAV(head))) throw silent(file);
  if (isClip(head, file.size)) {
    if (file.size - HEAD_BYTES > MAX_CLIP_SECONDS * RATE * SAMPLE_BYTES) throw tooLong(file);
    return new File([file], file.name, { type: CLIP_TYPE });
  }

  const { seconds, pictures } = await probe(file);
  const estimate = await estimated(file);
  const most = estimate ? ESTIMATE_RATIO * MAX_CLIP_SECONDS : MAX_CLIP_SECONDS + 1;
  if (Number.isFinite(seconds) && seconds >= most) throw tooLong(file);
  signal?.throwIfAborted();
  if (estimate && (await measured(file, signal)) > (MAX_CLIP_SECONDS + 1) * RATE)
    throw tooLong(file);
  const bytes = await read(file);
  let sound: AudioBuffer;
  try {
    sound = await new OfflineAudioContext(1, 1, RATE).decodeAudioData(bytes);
  } catch (cause) {
    throw pictures ? silent(file) : undecodable(file, cause);
  }
  if (sound.length === 0) throw silent(file);
  if (sound.length > MAX_CLIP_SECONDS * RATE) throw tooLong(file);
  signal?.throwIfAborted();

  const samples = await mixedDown(sound);
  signal?.throwIfAborted();
  const held = samples.length * SAMPLE_BYTES;
  return new File([wavHead(held), pcm(samples)], file.name, { type: CLIP_TYPE });
}
