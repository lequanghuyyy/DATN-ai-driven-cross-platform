// Every list endpoint is keyset-paginated and its `next_cursor` is OMITTED on the last
// page, not sent as null or an empty string. A client that treats a missing cursor as
// "keep going" would loop forever on the final page, so `null` is the only honest value
// here and callers must compare against null, never against a falsy value.
export interface Page<T> {
  items: T[];
  nextCursor: string | null;
}

export function pageOf<T>(body: unknown, key: string): Page<T> {
  if (typeof body !== 'object' || body === null) {
    throw new Error(`Phản hồi ${key} từ API không đúng định dạng.`);
  }
  const record = body as Record<string, unknown>;
  const rows = record[key];
  if (!Array.isArray(rows)) {
    throw new Error(`Phản hồi ${key} từ API không đúng định dạng.`);
  }
  return { items: rows as T[], nextCursor: typeof record.next_cursor === 'string' ? record.next_cursor : null };
}