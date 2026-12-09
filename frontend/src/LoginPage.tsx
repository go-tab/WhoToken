import { useEffect, useRef, useState, type FormEvent } from 'react';
import { api } from './api';
import type { SessionView } from './types';

const AUTO_USERNAME = 'admin';
const AUTO_PASSWORD = 'admin9986';
const MANUAL_LOGIN_KEY = 'whotoken_manual_login';

export default function LoginPage({ onSuccess, webLoginRequired = true, manualMode = false }: {
  onSuccess: (session: SessionView) => void;
  webLoginRequired?: boolean;
  manualMode?: boolean;
}) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [manual, setManual] = useState(manualMode || webLoginRequired);
  const submittingRef = useRef(false);
  const autoTried = useRef(false);

  const doLogin = async (nextUsername: string, nextPassword: string) => {
    if (submittingRef.current) return;
    submittingRef.current = true;
    setSubmitting(true);
    setError('');
    try {
      const user = await api<{ username: string; role: SessionView['role'] }>('/whotoken/v1/auth/login', {
        method: 'POST',
        body: { username: nextUsername.trim(), password: nextPassword },
      });
      sessionStorage.removeItem(MANUAL_LOGIN_KEY);
      onSuccess({
        authenticated: true,
        username: user.username,
        role: user.role,
        web_login_required: webLoginRequired,
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : '登录失败');
    } finally {
      submittingRef.current = false;
      setSubmitting(false);
    }
  };

  // 自动登录也要走完整登录页：首次挂载预填默认账户并提交，成功后由 App 跳转；
  // 用户主动退出或选择其他账号后本次会话不再自动提交，失败时也不自动重试、不静默放行。
  const autoEnabled = !webLoginRequired && !manual;
  useEffect(() => {
    if (!autoEnabled || autoTried.current) return;
    autoTried.current = true;
    setUsername(AUTO_USERNAME);
    setPassword(AUTO_PASSWORD);
    void doLogin(AUTO_USERNAME, AUTO_PASSWORD);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [autoEnabled]);

  const switchToManual = () => {
    sessionStorage.setItem(MANUAL_LOGIN_KEY, '1');
    setManual(true);
    setUsername('');
    setPassword('');
    setError('');
  };

  const restoreAuto = () => {
    sessionStorage.removeItem(MANUAL_LOGIN_KEY);
    setManual(false);
    setUsername(AUTO_USERNAME);
    setPassword(AUTO_PASSWORD);
    void doLogin(AUTO_USERNAME, AUTO_PASSWORD);
  };

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    void doLogin(username, password);
  };

  const manualHint = webLoginRequired || manual;

  return (
    <div className="login-screen">
      <form className="login-card" onSubmit={submit}>
        <div className="login-brand">Who<span>Token</span></div>
        <h1 className="login-title">登录调试台</h1>
        <p className="login-desc">
          {manualHint ? '请输入调试台账号后继续' : '自动登录模式：已填入默认管理员，正在提交…'}
        </p>
        <label>
          用户名
          <input
            value={username}
            onChange={(event) => setUsername(event.target.value)}
            autoComplete="username"
            autoFocus
          />
        </label>
        <label>
          密码
          <input
            type="password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            autoComplete="current-password"
          />
        </label>
        {error && <p className="error login-error" role="alert">{error}</p>}
        <button type="submit" className="primary" disabled={submitting}>
          {submitting ? (manualHint ? '登录中…' : '自动登录中…') : '登录'}
        </button>
        {!webLoginRequired && (
          manual
            ? <button type="button" className="link-button" onClick={restoreAuto}>恢复自动登录</button>
            : <button type="button" className="link-button" onClick={switchToManual}>使用其他账号登录</button>
        )}
        <p className="login-note">
          {manualHint
            ? '登录态有效期 12 小时；宿主验真接口不受登录影响。'
            : '可改用其他账号登录；登录后在左侧可随时退出。'}
        </p>
      </form>
    </div>
  );
}
