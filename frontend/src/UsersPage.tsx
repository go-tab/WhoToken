import { useCallback, useEffect, useState } from 'react';
import { api } from './api';
import type { UserRole, UserView } from './types';

interface CreateDraft {
  username: string;
  password: string;
  role: UserRole;
  enabled: boolean;
}

interface EditDraft {
  password: string;
  role: UserRole;
  enabled: boolean;
}

export default function UsersPage() {
  const [users, setUsers] = useState<UserView[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [creating, setCreating] = useState(false);
  const [createDraft, setCreateDraft] = useState<CreateDraft>({ username: '', password: '', role: 'user', enabled: true });
  const [editing, setEditing] = useState('');
  const [editDraft, setEditDraft] = useState<EditDraft>({ password: '', role: 'user', enabled: true });

  const reload = useCallback(async () => {
    try {
      const data = await api<{ users: UserView[] }>('/whotoken/v1/users');
      setUsers(data.users);
      setError('');
    } catch (err) {
      setError(err instanceof Error ? err.message : '载入账户失败');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const run = async (task: () => Promise<void>) => {
    setError('');
    try {
      await task();
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : '操作失败');
    }
  };

  const startEdit = (user: UserView) => {
    setCreating(false);
    setEditing(user.username);
    setEditDraft({ password: '', role: user.role, enabled: user.enabled });
  };

  const saveCreate = () => run(async () => {
    await api('/whotoken/v1/users', {
      method: 'POST',
      body: {
        username: createDraft.username.trim(),
        password: createDraft.password,
        role: createDraft.role,
        enabled: createDraft.enabled,
      },
    });
    setCreating(false);
    setCreateDraft({ username: '', password: '', role: 'user', enabled: true });
  });

  const saveEdit = (username: string) => run(async () => {
    await api(`/whotoken/v1/users/${encodeURIComponent(username)}`, {
      method: 'PUT',
      body: { password: editDraft.password, role: editDraft.role, enabled: editDraft.enabled },
    });
    setEditing('');
  });

  const toggleEnabled = (user: UserView) => run(async () => {
    await api(`/whotoken/v1/users/${encodeURIComponent(user.username)}`, {
      method: 'PUT',
      body: { enabled: !user.enabled },
    });
  });

  const remove = (user: UserView) => {
    if (!window.confirm(`确定删除账户 ${user.username}？`)) return;
    void run(async () => {
      await api(`/whotoken/v1/users/${encodeURIComponent(user.username)}`, { method: 'DELETE' });
    });
  };

  return (
    <div className="app users-page">
      <header>
        <h1>用户管理</h1>
        <p>管理员可新增账户、重置密码、调整角色与启停状态；至少保留一个启用的管理员。</p>
      </header>

      {error && <p className="error" role="alert">{error}</p>}

      <section className="card">
        <div className="card-heading">
          <h2>账户列表</h2>
          <div className="card-actions">
            <button type="button" className="primary" onClick={() => { setEditing(''); setCreating(true); }}>新增账户</button>
            <button type="button" onClick={() => void reload()}>重新载入</button>
          </div>
        </div>
        <div className="table-scroll">
          <table className="config-table">
            <thead>
              <tr><th>用户名</th><th>角色</th><th>状态</th><th>创建时间</th><th>操作</th></tr>
            </thead>
            <tbody>
              {loading && <tr><td colSpan={5}>载入中…</td></tr>}
              {!loading && users.length === 0 && <tr><td colSpan={5}>暂无账户。</td></tr>}
              {users.map((user) => (
                <tr key={user.username} className={editing === user.username ? 'active-row' : ''}>
                  <td><code>{user.username}</code></td>
                  <td>
                    {editing === user.username ? (
                      <select value={editDraft.role} onChange={(event) => setEditDraft({ ...editDraft, role: event.target.value as UserRole })}>
                        <option value="user">普通用户</option>
                        <option value="admin">管理员</option>
                      </select>
                    ) : user.role === 'admin' ? '管理员' : '普通用户'}
                  </td>
                  <td>
                    {editing === user.username ? (
                      <label className="checkbox-field">
                        <input
                          type="checkbox"
                          checked={editDraft.enabled}
                          onChange={(event) => setEditDraft({ ...editDraft, enabled: event.target.checked })}
                        />
                        启用
                      </label>
                    ) : <span className={`badge ${user.enabled ? 'ok' : 'bad'}`}>{user.enabled ? '启用' : '停用'}</span>}
                  </td>
                  <td>{user.created_at}</td>
                  <td>
                    {editing === user.username ? (
                      <div className="actions">
                        <button type="button" className="primary" onClick={() => void saveEdit(user.username)}>保存</button>
                        <button type="button" onClick={() => setEditing('')}>取消</button>
                      </div>
                    ) : (
                      <div className="row-actions">
                        <button type="button" onClick={() => startEdit(user)}>编辑</button>
                        <button type="button" onClick={() => toggleEnabled(user)}>{user.enabled ? '停用' : '启用'}</button>
                        <button type="button" onClick={() => remove(user)}>删除</button>
                      </div>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {editing && (
          <div className="user-inline-edit">
            <label>
              新密码（留空保持不变）
              <input type="password" value={editDraft.password} onChange={(event) => setEditDraft({ ...editDraft, password: event.target.value })} autoComplete="new-password" />
            </label>
          </div>
        )}
      </section>

      {creating && (
        <section className="card">
          <h2>新增账户</h2>
          <div className="form-grid">
            <label>
              用户名
              <input value={createDraft.username} onChange={(event) => setCreateDraft({ ...createDraft, username: event.target.value })} />
            </label>
            <label>
              密码（至少 6 位）
              <input type="password" value={createDraft.password} onChange={(event) => setCreateDraft({ ...createDraft, password: event.target.value })} autoComplete="new-password" />
            </label>
            <label>
              角色
              <select value={createDraft.role} onChange={(event) => setCreateDraft({ ...createDraft, role: event.target.value as UserRole })}>
                <option value="user">普通用户</option>
                <option value="admin">管理员</option>
              </select>
            </label>
            <label className="checkbox-field">
              <input type="checkbox" checked={createDraft.enabled} onChange={(event) => setCreateDraft({ ...createDraft, enabled: event.target.checked })} />
              启用
            </label>
          </div>
          <div className="actions">
            <button type="button" className="primary" onClick={() => void saveCreate()}>保存</button>
            <button type="button" onClick={() => setCreating(false)}>取消</button>
          </div>
        </section>
      )}
    </div>
  );
}
