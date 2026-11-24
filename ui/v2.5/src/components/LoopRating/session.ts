// fork: loop rating sessions are implicit. A session is a run of picks with no gap
// longer than SESSION_GAP_MS between them; the id lives in localStorage so a reload
// resumes it. There's no start or end step.

const KEY = "loopRating.session";
export const SESSION_GAP_MS = 30 * 60 * 1000;

interface IStored {
  id: string;
  last: number;
}

function newId() {
  try {
    return crypto.randomUUID();
  } catch {
    return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
  }
}

function read(): IStored | undefined {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "null");
    if (v && typeof v.id === "string" && typeof v.last === "number") return v;
  } catch {
    // private window or blocked storage: a fresh session each load is fine
  }
  return undefined;
}

function write(s: IStored) {
  try {
    localStorage.setItem(KEY, JSON.stringify(s));
  } catch {
    // ignore
  }
}

// currentSession returns the running session, or starts one after a long gap.
export function currentSession(now = Date.now()): string {
  const s = read();
  if (s && now - s.last <= SESSION_GAP_MS) return s.id;
  const id = newId();
  write({ id, last: now });
  return id;
}

// touchSession records a pick, keeping the session alive.
export function touchSession(id: string, now = Date.now()) {
  write({ id, last: now });
}

// newSession starts a fresh session now (for "another round").
export function newSession(now = Date.now()): string {
  const id = newId();
  write({ id, last: now });
  return id;
}
