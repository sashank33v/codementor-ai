// F2 sends bearer tokens in JSON; never put them in URLs or persistent localStorage.
export type User = { id: string; display_name: string; email: string; created_at: string };
export type Preferences = { preferred_language_id: number | null; explanation_language: 'english' | 'telgish'; preferred_difficulty: 'easy' | 'medium' | 'hard'; preferred_practice_mode: 'guided' | 'strict' };
export type Language = { id: number; slug: string; name: string; execution_enabled: boolean; generation_enabled: boolean; review_enabled: boolean; testing_enabled: boolean };
type Pair = { access_token: string; refresh_token: string; expires_in: number; token_type: string };
export type Session = { status: 'loading' | 'anonymous' | 'authenticated'; user: User | null; notice: string };
type StorageLike = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;
export const REFRESH_KEY = 'codementor.session.refresh.v1';
export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) { super(message); this.status = status; }
}
export function validateRegistration(name: string, email: string, password: string, confirmation: string): string {
  if (!name.trim() || Array.from(name.trim()).length > 100 || name.includes('\0')) return 'Enter a display name of 1–100 characters.';
  if (!/^[A-Za-z0-9!#$%&\x27*+\-/=?^_`{|}~]+(?:\.[A-Za-z0-9!#$%&\x27*+\-/=?^_`{|}~]+)*@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)*$/.test(email.trim()) || email.trim().length > 254) return 'Enter a valid email address.';
  if (Array.from(password).length < 15 || Array.from(password).length > 128 || new TextEncoder().encode(password).length > 512) return 'Use a password of 15–128 characters.';
  if (password !== confirmation) return 'Passwords do not match.';
  return '';
}
function isPair(value: unknown): value is Pair {
  if (!value || typeof value !== 'object') return false;
  const p = value as Partial<Pair>;
  return typeof p.access_token === 'string' && !!p.access_token && typeof p.refresh_token === 'string' && /^[A-Za-z0-9_-]{43}$/.test(p.refresh_token) && p.token_type === 'Bearer' && typeof p.expires_in === 'number' && p.expires_in > 0;
}
function isUser(value: unknown): value is User {
  if (!value || typeof value !== 'object') return false;
  const u = value as Partial<User>;
  return [u.id, u.display_name, u.email, u.created_at].every(x => typeof x === 'string' && x.length > 0);
}
export class AuthClient {
  private fetcher: typeof fetch;
  private storage: StorageLike | null;
  private access = '';
  private refresh = '';
  private epoch = 0;
  private state: Session = { status: 'loading', user: null, notice: '' };
  private listeners = new Set<() => void>();
  private restoring: Promise<void> | null = null;
  private rotating: Promise<void> | null = null;
  private signingIn = false;
  constructor(fetcher: typeof fetch, storage: StorageLike | null) { this.fetcher = fetcher; this.storage = storage; }
  snapshot = () => this.state;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  private publish(state: Session) { this.state = state; this.listeners.forEach(fn => fn()); }
  private clear(notice = '') { this.epoch++; this.access = ''; this.refresh = ''; try { this.storage?.removeItem(REFRESH_KEY); } catch { /* unavailable storage */ } this.publish({ status: 'anonymous', user: null, notice }); }
  private save(pair: unknown) {
    if (!isPair(pair)) throw new ApiError(502, 'Invalid session response. Sign in again.');
    this.access = pair.access_token; this.refresh = pair.refresh_token;
    try { this.storage?.setItem(REFRESH_KEY, this.refresh); } catch { /* memory-only session */ }
  }
  private async send<T>(path: string, method = 'GET', body?: unknown, access = ''): Promise<T> {
    // Same-origin /api/v1 only. Never send credentials to an arbitrary URL.
    if (!/^\/[a-zA-Z0-9_/-]+(?:\?[^#]*)?$/.test(path) || path.startsWith('//') || path.includes('..')) throw new Error('Invalid API path');
    const headers: Record<string, string> = { Accept: 'application/json' };
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    if (access) headers.Authorization = `Bearer ${access}`;
    let res: Response;
    try { res = await this.fetcher('/api/v1' + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), cache: 'no-store', credentials: 'same-origin', redirect: 'error', ...(path.startsWith('/github/') ? {signal: AbortSignal.timeout(/\/approve$/.test(path) && method === 'POST' ? 90000 : 55000)} : /^\/(questions|practice|mentor)(?:\/|\?|$)/.test(path) ? {signal: AbortSignal.timeout(path === '/questions/generate' && method === 'POST' ? 440000 : /\/submit$/.test(path) && method === 'POST' ? 140000 : /\/sample$/.test(path) && method === 'POST' ? 65000 : path === '/mentor/messages' && method === 'POST' ? 200000 : 20000)} : path === '/execution/run' || path.startsWith('/execution/submissions/') || path.startsWith('/execution/sessions/') || /^\/reviews(?:\/|\?|$)/.test(path) || path.startsWith('/auth/') || path.startsWith('/progress/') || path === '/languages' || path.startsWith('/users/me') ? {signal: AbortSignal.timeout(path === '/execution/run' ? 65000 : path === '/reviews' && method === 'POST' ? 320000 : path.startsWith('/auth/') ? 15000 : 20000)} : {}) }); }
    catch { throw new ApiError(0, 'Cannot reach CodeMentor. Check the backend and try again.'); }
    if (!res.ok) {
      const data: unknown = await res.json().catch(() => null);
      const message = data && typeof data === 'object' && 'error' in data && typeof data.error === 'string' ? data.error : 'Request failed.';
      const retry = res.headers.get('Retry-After');
      throw new ApiError(res.status, res.status === 429 ? `Too many requests. ${retry && /^\d+$/.test(retry) ? `Try again in ${retry} seconds.` : 'Try again shortly.'}` : message);
    }
    if (res.status === 204) return undefined as T;
    try { return await res.json() as T; } catch { throw new ApiError(502, 'Invalid backend response.'); }
  }
  private rotate(): Promise<void> {
    if (this.rotating) return this.rotating;
    const token = this.refresh, epoch = this.epoch;
    if (!token) return Promise.reject(new ApiError(401, 'Sign in to continue.'));
    // Never retry an uncertain rotation: the server invalidates reused refresh tokens.
    this.rotating = (async () => {
      try {
        const pair = await this.send<Pair>('/auth/refresh', 'POST', { refresh_token: token });
        if (epoch !== this.epoch) throw new ApiError(401, 'Session changed.');
        this.save(pair);
      } catch (error) {
        if (epoch === this.epoch) this.clear('Session could not be renewed. Please sign in again.');
        throw error;
      }
    })().finally(() => { this.rotating = null; });
    return this.rotating;
  }
  restore(): Promise<void> {
    if (this.restoring) return this.restoring;
    this.restoring = (async () => {
      try { this.refresh = this.storage?.getItem(REFRESH_KEY) || ''; } catch { /* storage unavailable */ }
      if (!this.refresh) { this.clear(); return; }
      try {
        await this.rotate();
        const data = await this.request<{user: User}>('/auth/me');
        if (!isUser(data.user)) throw new ApiError(502, 'Invalid profile response.');
        this.publish({ status: 'authenticated', user: data.user, notice: '' });
      } catch { if (this.state.status !== 'anonymous') this.clear('Session could not be restored. Please sign in again.'); }
    })();
    return this.restoring;
  }
  async register(name: string, email: string, password: string): Promise<void> {
    await this.send('/auth/register', 'POST', { display_name: name.trim(), email: email.trim().toLowerCase(), password });
  }
  async signIn(email: string, password: string): Promise<void> {
    if (this.signingIn || this.state.status === 'authenticated') throw new ApiError(409, 'A sign-in is already active.');
    this.signingIn = true;
    try {
      const data = await this.send<Pair & {user: User}>('/auth/login', 'POST', { email: email.trim().toLowerCase(), password });
      if (!isPair(data) || !isUser(data.user)) throw new ApiError(502, 'Invalid login response.');
      this.epoch++; this.save(data); this.publish({ status: 'authenticated', user: data.user, notice: '' });
    } finally { this.signingIn = false; }
  }
  async request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
    if (!this.access) throw new ApiError(401, 'Sign in to continue.');
    const access = this.access, epoch = this.epoch;
    const checkEpoch = () => { if (epoch !== this.epoch) throw new ApiError(401, 'Session changed.'); };
    try { const result = await this.send<T>(path, method, body, access); checkEpoch(); return result; }
    catch (error) {
      checkEpoch();
      if (!(error instanceof ApiError) || error.status !== 401) throw error;
      if (this.access === access) await this.rotate();
      checkEpoch();
      try { const result = await this.send<T>(path, method, body, this.access); checkEpoch(); return result; }
      catch (second) { if (epoch === this.epoch && second instanceof ApiError && second.status === 401) this.clear('Session expired. Please sign in again.'); throw second; }
    }
  }
  async updateName(name: string): Promise<void> {
    const {user} = await this.request<{user: User}>('/users/me', 'PATCH', { display_name: name.trim() });
    if (!isUser(user)) throw new ApiError(502, 'Invalid profile response.');
    this.publish({ status: 'authenticated', user, notice: '' });
  }
  async signOut(): Promise<void> {
    try { await this.request('/auth/logout', 'POST'); this.clear('Signed out.'); }
    catch { this.clear('Signed out on this tab only. Server session revocation could not be confirmed.'); }
  }
}
