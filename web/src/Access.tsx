import { useContext, useState, type ReactNode } from 'react'
import {
  Building2,
  CircleHelp,
  KeyRound,
  LockKeyhole,
  Pencil,
  Plus,
  ShieldCheck,
  Trash2,
  UserPlus,
  UsersRound,
} from 'lucide-react'
import {
  api,
  Clock,
  message,
  roles,
  sessionChanged,
  useQuery,
  type Agent,
  type Overview,
  type Role,
  type User,
} from './api'
import { ErrorNote, Modal } from './ui'
import './access.css'
import { TwoFactor } from './TwoFactor'

type AccountRow = User & { enabled: boolean; groupIds: number[] }
type Group = { id: number; name: string; agentIds: number[] }
type Directory = { version: number; users: AccountRow[]; groups: Group[] }
type Edit = { kind: 'users'; user?: AccountRow } | { kind: 'groups'; group?: Group }
type Snapshot = { entry: Edit; directory: Directory; agents: Agent[]; remove: boolean }

const rights = {
  viewer: 'Grubundaki ajanları, ölçümleri, logları ve alarmları görüntüler.',
  operator:
    'Kendi gruplarında takibi ve kuralları yönetir, kayıtları analiz eder ve log alarmlarını çözer.',
  admin:
    'Tüm müşteri verilerine, ajan anahtarlarına ve merkez ayarlarına erişir. Kullanıcıları ve izinleri yönetir.',
}

type FormProps = {
  title: string
  close: () => void
  submit: (form: FormData) => Promise<void>
  children: ReactNode
  label: string
  remove?: boolean
}

function AccessForm({ title, close, submit, children, label, remove }: FormProps) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function save(data: FormData) {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await submit(data)
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      title={title}
      close={() => {
        if (!busy) close()
      }}
    >
      <form
        className="access-form"
        onSubmit={(e) => {
          e.preventDefault()
          void save(new FormData(e.currentTarget))
        }}
      >
        {children}
        <ErrorNote text={error} />
        <div className="end">
          <button type="button" className="secondary" onClick={close} disabled={busy}>
            Vazgeç
          </button>
          <button className={remove ? 'secondary danger' : 'primary'} disabled={busy}>
            {busy ? 'Kaydediliyor…' : label}
          </button>
        </div>
      </form>
    </Modal>
  )
}

function PasswordField({ optional = false }: { optional?: boolean }) {
  return (
    <label className="field">
      {optional ? 'Yeni parola (isteğe bağlı)' : 'Yeni parola'}
      <input
        type="password"
        autoComplete="new-password"
        name="password"
        required={!optional}
        minLength={4}
        maxLength={1024}
        aria-describedby="password-tip"
      />
      <small id="password-tip">
        En az 4 karakter kullanın.{optional && ' Boş bırakırsanız mevcut parola korunur.'}
      </small>
    </label>
  )
}

export function Account({ user, close, help }: { user: User; close: () => void; help: () => void }) {
  const [editing, setEditing] = useState(false)
  const [factor, show] = useState(false)
  if (factor) return <TwoFactor close={close} />
  if (editing)
    return (
      <AccessForm
        title="Parolamı değiştir"
        label="Parolayı değiştir"
        close={close}
        submit={async (f) => {
          if (f.get('password') !== f.get('repeat')) throw new Error('Yeni parolalar eşleşmiyor.')
          await api('session/password', 'PUT', {
            current: f.get('current'),
            password: f.get('password'),
          })
          sessionChanged()
          window.dispatchEvent(new Event('signedout'))
        }}
      >
        <input type="hidden" autoComplete="username" value={user.username} />
        <label className="field">
          Mevcut parola
          <input required type="password" autoComplete="current-password" name="current" />
        </label>
        <PasswordField />
        <label className="field">
          Yeni parolayı doğrulayın
          <input required type="password" autoComplete="new-password" name="repeat" />
        </label>
        <p>Tüm oturumlarınız kapanacak. Yeni parolanızla tekrar giriş yapın.</p>
      </AccessForm>
    )
  return (
    <Modal title="Hesabım" close={close}>
      <div>
        <h3>
          {user.username} · {roles[user.role]}
        </h3>
        <p>{rights[user.role]}</p>
      </div>
      {user.id === 0 ? (
        <p>Kurulum yöneticisinin parolası merkez sunucuda değiştirilir.</p>
      ) : (
        <button className="secondary" onClick={() => setEditing(true)}>
          <KeyRound /> Parolamı değiştir
        </button>
      )}
      <button className="secondary" onClick={() => show(true)}>
        <ShieldCheck /> İki adımlı doğrulama
      </button>
      {user.role === 'admin' && (
        <a href="#access" className="link" onClick={close}>
          <UsersRound /> Erişim yönetimi
        </a>
      )}
      <button className="link" onClick={help}>
        <CircleHelp />
        Yardım
      </button>
    </Modal>
  )
}

function Selection({
  legend,
  options,
  ids,
  select,
  empty,
}: {
  legend: string
  options: { id: number; name: string; note?: string; unavailable?: boolean }[]
  ids: number[]
  select: (ids: number[]) => void
  empty: string
}) {
  return (
    <fieldset className="access-selection">
      <legend>
        {legend} <span className="num">{ids.length} seçili</span>
      </legend>
      {options.length ? (
        <div>
          {options.map((o) => (
            <label key={o.id} className="access-check">
              <input
                type="checkbox"
                checked={ids.includes(o.id)}
                disabled={o.unavailable}
                onChange={(e) =>
                  select(e.target.checked ? [...ids, o.id] : ids.filter((id) => id !== o.id))
                }
              />
              <span>
                {o.name}
                {o.note && <small>{o.note}</small>}
              </span>
            </label>
          ))}
        </div>
      ) : (
        <p>{empty}</p>
      )}
    </fieldset>
  )
}

function Editor({
  snapshot,
  close,
  done,
}: {
  snapshot: Snapshot
  close: () => void
  done: (text: string) => void
}) {
  const { entry, directory, agents, remove } = snapshot
  const { groups, version } = directory
  const user = entry.kind === 'users' ? entry.user : undefined
  const group = entry.kind === 'groups' ? entry.group : undefined
  const [role, setRole] = useState<Role>(user?.role ?? 'viewer')
  const [ids, select] = useState(user?.groupIds ?? group?.agentIds ?? [])
  const id = user?.id ?? group?.id
  const path = 'access/' + entry.kind + (id ? '/' + id : '')
  if (remove)
    return (
      <AccessForm
        title={user ? 'Kullanıcıyı sil' : 'Grubu sil'}
        label="Sil"
        remove
        close={close}
        submit={async () => {
          await api(path, 'DELETE', { version })
          done(user ? 'Kullanıcı silindi.' : 'Müşteri grubu silindi.')
        }}
      >
        <p>
          <strong>{user?.username ?? group?.name}</strong> kalıcı olarak silinecek. Ajanlar ve kayıtlar
          korunacak.
        </p>
      </AccessForm>
    )
  if (entry.kind === 'groups')
    return (
      <AccessForm
        title={group ? 'Grubu düzenle' : 'Müşteri grubu ekle'}
        label={group ? 'Kaydet' : 'Grup oluştur'}
        close={close}
        submit={async (f) => {
          await api(path, id ? 'PUT' : 'POST', { version, name: f.get('name'), agentIds: ids })
          done(group ? 'Müşteri grubu güncellendi.' : 'Müşteri grubu oluşturuldu.')
        }}
      >
        <label className="field">
          Grup adı
          <input required name="name" maxLength={80} defaultValue={group?.name} autoComplete="off" />
        </label>
        <p>
          Grup üyeleri seçilen ajanların <strong>tüm geçmişini ve yeni kayıtlarını</strong> görebilir.
          Başka bir gruptaki ajanı önce o gruptan çıkarın. Gruba bağlı bildirim kuralları da bu seçimi
          kullanır.
        </p>
        <Selection
          legend="Ajanlar"
          ids={ids}
          select={select}
          empty="Henüz ajan yok. Gruba daha sonra ajan ekleyebilirsiniz."
          options={agents.map((a) => {
            const assigned = groups.find((g) => g.id !== id && g.agentIds.includes(a.id))
            return {
              id: a.id,
              name: a.name,
              unavailable: !!assigned,
              note: [a.ip, a.removedAt ? 'Kaldırıldı' : '', assigned?.name].filter(Boolean).join(' · '),
            }
          })}
        />
        {group && <small>Ajan seçimi değiştiğinde bu grubun üyeleri tekrar oturum açar.</small>}
      </AccessForm>
    )
  return (
    <AccessForm
      title={user ? 'Kullanıcıyı düzenle' : 'Kullanıcı ekle'}
      label={user ? 'Kaydet' : 'Kullanıcı oluştur'}
      close={close}
      submit={async (f) => {
        await api(path, id ? 'PUT' : 'POST', {
          version,
          username: f.get('username'),
          password: f.get('password'),
          role,
          enabled: f.has('enabled'),
          groupIds: role === 'admin' ? [] : ids,
        })
        done(user ? 'Kullanıcı güncellendi. Önceki oturumları kapatıldı.' : 'Kullanıcı oluşturuldu.')
      }}
    >
      <label className="field">
        Kullanıcı adı
        <input
          required
          name="username"
          autoComplete="off"
          autoCapitalize="none"
          readOnly={!!user}
          defaultValue={user?.username}
          spellCheck={false}
          minLength={3}
          maxLength={48}
          pattern="[a-zA-Z0-9][a-zA-Z0-9._\-]{2,47}"
          aria-describedby={user ? undefined : 'username-tip'}
        />
        {!user && (
          <small id="username-tip">
            3–48 karakter kullanın. İngilizce harf veya rakamla başlayın. Nokta, tire ve alt çizgi
            ekleyebilirsiniz.
          </small>
        )}
      </label>
      <PasswordField optional={!!user} />
      <label className="field">
        Rol
        <select
          value={role}
          aria-describedby="role-rights"
          onChange={(e) => setRole(e.target.value as Role)}
        >
          <option value="viewer">İzleyici</option>
          <option value="operator">Operatör</option>
          <option value="admin">Yönetici</option>
        </select>
        <small id="role-rights" aria-live="polite">
          {rights[role]}
        </small>
      </label>
      {role === 'admin' ? (
        <label className="access-check">
          <input type="checkbox" required defaultChecked={user?.role === 'admin'} />
          Tüm merkezi yönetme yetkisi veriyorum.
        </label>
      ) : (
        <>
          <Selection
            legend="Müşteri grupları"
            ids={ids}
            select={select}
            options={groups}
            empty="Henüz müşteri grubu yok."
          />
          {!ids.length && <p className="notice">Grup seçilmezse kullanıcı hiçbir ajanı göremez.</p>}
        </>
      )}
      <label className="access-check">
        <input type="checkbox" name="enabled" defaultChecked={user?.enabled ?? true} />
        Hesap etkin
      </label>
      {user && <small>Kaydettiğinizde bu kullanıcının açık oturumları kapanır.</small>}
    </AccessForm>
  )
}

export function Access({ overview }: { overview: Overview }) {
  const { data, error } = useQuery<Directory>('access')
  const { reload } = useContext(Clock)
  const [dialog, open] = useState<Snapshot>()
  const [success, report] = useState('')
  if (!data)
    return error ? (
      <ErrorNote text={error} retry={reload} />
    ) : (
      <p role="status">Erişim ayarları yükleniyor…</p>
    )
  const { users, groups } = data
  const { agents, user } = overview
  const assigned = new Set(groups.flatMap((g) => g.agentIds))
  const unassigned = agents.filter((a) => !assigned.has(a.id))
  function launch(entry: Edit, remove = false) {
    report('')
    open({ entry, remove, directory: data!, agents })
  }
  return (
    <>
      <ErrorNote text={error} retry={reload} />
      <div className="access-feedback accent" role="status">
        {success}
      </div>
      <section className="panel access-section" aria-labelledby="group-heading">
        <div className="spread">
          <h2 id="group-heading">
            <Building2 /> Müşteri grupları <span className="num">{groups.length}</span>
          </h2>
          <button className="secondary" onClick={() => launch({ kind: 'groups' })}>
            <Plus /> Grup ekle
          </button>
        </div>
        {!groups.length && (
          <p>Önce bir müşteri grubu oluşturup ajanları seçin. Sonra kullanıcılara grup erişimi verin.</p>
        )}
        {groups.map((g) => {
          const count = users.filter((u) => u.groupIds.includes(g.id)).length
          const machines = agents.filter((a) => g.agentIds.includes(a.id)).map((a) => a.name)
          return (
            <div key={g.id} className="directory-row group-row">
              <strong>{g.name}</strong>
              <div>
                {g.agentIds.length} ajan{machines.length > 0 && <small>{machines.join(', ')}</small>}
              </div>
              <span>{count} üye</span>
              <div className="end">
                {!count && !g.agentIds.length && (
                  <button
                    className="icon"
                    aria-label={g.name + ' grubunu sil'}
                    onClick={() => launch({ kind: 'groups', group: g }, true)}
                  >
                    <Trash2 />
                  </button>
                )}
                <button
                  className="icon"
                  aria-label={g.name + ' grubunu düzenle'}
                  title="Grubu düzenle"
                  onClick={() => launch({ kind: 'groups', group: g })}
                >
                  <Pencil />
                </button>
              </div>
            </div>
          )
        })}
        {!!unassigned.length && (
          <div className="unassigned">
            <LockKeyhole size={16} />
            <div>
              <strong>{unassigned.length} grupsuz ajan</strong> · Yalnızca yöneticiler görebilir.
              <small>{unassigned.map((a) => a.name).join(', ')}</small>
            </div>
          </div>
        )}
      </section>
      <section className="panel access-section" aria-labelledby="user-heading">
        <div className="spread">
          <h2 id="user-heading">
            <UsersRound /> Kullanıcılar <span className="num">{users.length}</span>
          </h2>
          <button className="primary" onClick={() => launch({ kind: 'users' })}>
            <UserPlus /> Kullanıcı ekle
          </button>
        </div>
        <div className="directory-row user-labels" aria-hidden="true">
          <span>Kullanıcı adı</span>
          <span>Rol</span>
          <span>Erişim</span>
          <span>Durum</span>
        </div>
        {users.map((u) => (
          <div key={u.id} className="directory-row user-row">
            <strong>
              {u.username}
              {u.id === user.id && <small>Oturumunuz</small>}
            </strong>
            <span>{roles[u.role]}</span>
            <span>
              {u.role === 'admin'
                ? 'Tüm ajanlar'
                : groups
                    .filter((g) => u.groupIds.includes(g.id))
                    .map((g) => g.name)
                    .join(', ') || 'Grup atanmamış'}
            </span>
            <span className={u.enabled ? 'accent' : 'muted'}>{u.enabled ? 'Etkin' : 'Devre dışı'}</span>
            <div className="end">
              {!u.enabled && (
                <button
                  className="icon"
                  aria-label={u.username + ' kullanıcısını sil'}
                  onClick={() => launch({ kind: 'users', user: u }, true)}
                >
                  <Trash2 />
                </button>
              )}
              {u.id !== 0 && u.id !== user.id ? (
                <button
                  className="icon"
                  aria-label={u.username + ' kullanıcısını düzenle'}
                  title="Kullanıcıyı düzenle"
                  onClick={() => launch({ kind: 'users', user: u })}
                >
                  <Pencil />
                </button>
              ) : (
                <span className="icon" title={u.id === 0 ? 'Kurulum yöneticisi' : 'Kendi hesabınız'}>
                  <ShieldCheck />
                </span>
              )}
            </div>
          </div>
        ))}
      </section>
      {dialog && (
        <Editor
          snapshot={dialog}
          close={() => open(undefined)}
          done={(text) => {
            open(undefined)
            report(text)
            reload()
          }}
        />
      )}
    </>
  )
}
