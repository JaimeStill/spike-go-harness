// The bytes of a stored file, read from the URL the service gives it. The response's headers say
// the file's type and size before its body is read, so a caller reads only what it can show: the
// API's client decodes a body by its type and gives no headers. Text comes with the bytes it was
// decoded from, since decoding drops a byte order mark and replaces what isn't UTF-8.
// See ../../../chat/files.go

import type { Problem, Result } from "@standards-lab/web-app-sdk/api.js";

/** The form a file's content is read in: its text, or its bytes as a Blob. */
export type Form = "text" | "blob";

/** A file as the service answers it: its media type, its size in bytes, undefined when the
 * response doesn't say, and its content, undefined when the caller wanted none. */
export interface StoredFile {
  type: string;
  size?: number;
  content?: string | Blob;
  /** The bytes of a content that is text. */
  bytes?: Uint8Array;
}

/** Reads the file at `url`, its content in the form `wants` gives for its type and size, or, when
 * it gives none, nothing of its body. Resolves to the service's problem when it refuses, and to a
 * network error's, status 0, when the read fails or `signal` aborts it. */
export async function readFile(
  url: string,
  wants: (type: string, size: number | undefined) => Form | undefined,
  signal: AbortSignal,
): Promise<Result<StoredFile>> {
  try {
    const response = await fetch(url, { signal });
    if (!response.ok) return { ok: false, problem: await problemOf(response) };
    const type = response.headers.get("Content-Type") ?? "";
    const length = response.headers.get("Content-Length");
    const size = length === null ? undefined : Number(length);
    const form = wants(type, size);
    if (form === undefined) {
      await response.body?.cancel();
      return { ok: true, data: { type, size } };
    }
    if (form === "blob") {
      return { ok: true, data: { type, size, content: await response.blob() } };
    }
    const bytes = new Uint8Array(await response.arrayBuffer());
    return { ok: true, data: { type, size, content: new TextDecoder().decode(bytes), bytes } };
  } catch {
    return { ok: false, problem: { type: "about:blank", status: 0, title: "Network error" } };
  }
}

async function problemOf(response: Response): Promise<Problem> {
  const { status } = response;
  const title = response.statusText || `HTTP ${status}`;
  const said = (await response.json().catch(() => undefined)) as Partial<Problem> | undefined;
  return { type: "about:blank", title, ...said, status };
}
