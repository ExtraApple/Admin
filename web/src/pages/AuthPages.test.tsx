// @vitest-environment jsdom
import { act, useSyncExternalStore } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from 'vitest';
import type { SessionSnapshot } from '@/lib/session-state';
import { LoginPage, RegisterPage } from './AuthPages';

interface FixtureSession extends SessionSnapshot {
  login(input: { username: string; password: string; captcha_id: string; captcha_code: string }): Promise<void>;
  beginLogin(): void;
}

const sessionFixture = vi.hoisted(() => ({ current: {} as FixtureSession, listeners: new Set<() => void>() }));

vi.mock('@/lib/session', () => ({
  useSession: () => useSyncExternalStore(
    (listener: () => void) => { sessionFixture.listeners.add(listener); return () => sessionFixture.listeners.delete(listener); },
    () => sessionFixture.current,
  ),
}));

function envelope(data: unknown, status = 200, errorCode = '', msg = status === 200 ? 'success' : 'request validation failed') {
  return new Response(JSON.stringify({ code: status, error_code: errorCode, msg, data }), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function setInputValue(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
  setter?.call(input, value);
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

async function flush() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe('AuthPages password policy and legacy login compatibility', () => {
  let container: HTMLDivElement;
  let root: Root;
  let disposeRouter: (() => void) | undefined;
  let loginMock: Mock<(input: { username: string; password: string; captcha_id: string; captcha_code: string }) => Promise<void>>;
  let previousTheme: Window['AdminWorkbenchTheme'];

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    previousTheme = window.AdminWorkbenchTheme;
    const themeSnapshot = { mode: 'light' as const, appearance: 'light' as const };
    window.AdminWorkbenchTheme = {
      getSnapshot: () => themeSnapshot,
      subscribe: () => () => {},
      setMode: () => {},
    };
    loginMock = vi.fn(async () => {});
    sessionFixture.current = {
      phase: 'anonymous',
      context: null,
      sessionId: null,
      userRevision: 0,
      notice: null,
      login: loginMock,
      beginLogin: vi.fn(),
    };
    container = document.createElement('div');
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(async () => {
    await act(async () => {
      root.unmount();
      disposeRouter?.();
    });
    disposeRouter = undefined;
    container.remove();
    window.AdminWorkbenchTheme = previousTheme;
    vi.unstubAllGlobals();
  });

  async function mount(path: '/register' | '/login') {
    const router = createMemoryRouter(
      [
        { path: '/login', element: <LoginPage /> },
        { path: '/register', element: <RegisterPage /> },
        { path: '/', element: <div data-testid="home">home</div> },
      ],
      { initialEntries: [path] },
    );
    disposeRouter = router.dispose;
    await act(async () => {
      root.render(<RouterProvider router={router} />);
    });
    await flush();
    return router;
  }

  it('blocks invalid registration passwords locally, clears stale username-match errors on username edit, and submits once fixed', async () => {
    const registerBodies: unknown[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url === '/api/captcha') {
        return envelope({ captcha_id: 'cap-1', captcha_img: 'data:image/png;base64,iVBORw0KGgo=' });
      }
      if (url === '/api/register' && init?.method === 'POST') {
        registerBodies.push(JSON.parse(init.body as string));
        return envelope({ id: 10, username: 'bob', nickname: '', avatar: '/api/avatars/default', email: 'alice@example.test', role: 'user', status: 1 });
      }
      throw new Error(`Unexpected ${init?.method || 'GET'} ${url}`);
    }));

    await mount('/register');
    const username = container.querySelector<HTMLInputElement>('#username')!;
    const email = container.querySelector<HTMLInputElement>('#email')!;
    const password = container.querySelector<HTMLInputElement>('#password')!;
    const captcha = container.querySelector<HTMLInputElement>('#captcha_code')!;
    const submit = container.querySelector<HTMLButtonElement>('button[type="submit"]')!;

    await act(async () => {
      setInputValue(username, 'alice');
      setInputValue(email, 'alice@example.test');
      setInputValue(captcha, '123456');
      setInputValue(password, 'Aa1!界界界');
    });
    await act(async () => { submit.click(); });
    await flush();
    expect(registerBodies).toHaveLength(0);
    expect(password.getAttribute('aria-invalid')).toBe('true');
    expect(container.querySelector('#password-errors')?.textContent).toContain('8 个字符');

    await act(async () => { setInputValue(password, 'Valid Pass1!'); });
    await act(async () => { submit.click(); });
    await flush();
    expect(registerBodies).toHaveLength(0);
    expect(container.querySelector('#password-errors')?.textContent).toContain('空白');

    await act(async () => { setInputValue(password, 'MyAlice123!'); });
    await act(async () => { submit.click(); });
    await flush();
    expect(registerBodies).toHaveLength(0);
    expect(container.querySelector('#password-errors')?.textContent).toContain('用户名');

    // Editing username must clear the stale username-based password error immediately.
    await act(async () => { setInputValue(username, 'bob'); });
    expect(container.querySelector('#password-errors')).toBeNull();
    expect(password.getAttribute('aria-invalid')).toBe('false');

    await act(async () => { submit.click(); });
    await flush();
    expect(registerBodies).toEqual([{
      username: 'bob',
      nickname: '',
      email: 'alice@example.test',
      password: 'MyAlice123!',
      captcha_code: '123456',
      captcha_id: 'cap-1',
    }]);
    expect(container.textContent).toContain('账号已创建');
  });

  it('shows localized server 422 IDENTITY_PASSWORD_INVALID on the password field during registration', async () => {
    let captchaCount = 0;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url === '/api/captcha') {
        captchaCount += 1;
        return envelope({ captcha_id: `cap-${captchaCount}`, captcha_img: 'data:image/png;base64,iVBORw0KGgo=' });
      }
      if (url === '/api/register' && init?.method === 'POST') {
        return envelope(
          { fields: [{ field: 'password', error_code: 'IDENTITY_PASSWORD_INVALID', message: 'password does not meet the security requirements' }] },
          422,
          'IDENTITY_VALIDATION_INVALID',
        );
      }
      throw new Error(`Unexpected ${init?.method || 'GET'} ${url}`);
    }));

    await mount('/register');
    await act(async () => {
      setInputValue(container.querySelector<HTMLInputElement>('#username')!, 'bob');
      setInputValue(container.querySelector<HTMLInputElement>('#email')!, 'bob@example.test');
      setInputValue(container.querySelector<HTMLInputElement>('#password')!, 'Str0ng#Pass2026');
      setInputValue(container.querySelector<HTMLInputElement>('#captcha_code')!, '123456');
    });
    await act(async () => { container.querySelector<HTMLButtonElement>('button[type="submit"]')!.click(); });
    await flush();

    const errors = container.querySelector('#password-errors')?.textContent ?? '';
    expect(errors).toContain('密码至少 8 位且不超过 72 字节');
    expect(errors).toContain('不能包含空白、控制字符或用户名');
    expect(container.querySelector<HTMLInputElement>('#password')?.value).toBe('Str0ng#Pass2026');
  });

  it('does not enforce new-password restrictions on login for legacy passwords', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/captcha') {
        return envelope({ captcha_id: 'cap-login', captcha_img: 'data:image/png;base64,iVBORw0KGgo=' });
      }
      throw new Error(`Unexpected GET ${url}`);
    }));

    const legacyPassword = `alice legacy ${'x'.repeat(72)}`;
    await mount('/login');
    await act(async () => {
      setInputValue(container.querySelector<HTMLInputElement>('#username')!, 'alice');
      setInputValue(container.querySelector<HTMLInputElement>('#password')!, legacyPassword);
      setInputValue(container.querySelector<HTMLInputElement>('#captcha_code')!, '654321');
    });
    await act(async () => { container.querySelector<HTMLButtonElement>('button[type="submit"]')!.click(); });
    await flush();

    expect(loginMock).toHaveBeenCalledExactlyOnceWith({
      username: 'alice',
      password: legacyPassword,
      captcha_id: 'cap-login',
      captcha_code: '654321',
    });
  });
});
