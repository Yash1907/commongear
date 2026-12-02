import { useEffect, useState } from "react";
import { Plus, Download, Settings, Upload, Package } from "lucide-react";
type API = (path: string, init?: RequestInit) => Promise<any>;
type Org = {
  id: string;
  name: string;
  timezone: string;
  approval_required: boolean;
  max_duration_hours: number;
};
export function Onboarding({
  api,
  onJoined,
}: {
  api: API;
  onJoined: (id?: string) => Promise<void>;
}) {
  const [name, setName] = useState(""),
    [slug, setSlug] = useState(""),
    [invite, setInvite] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const act = async (join: boolean) => {
    setError("");
    setBusy(true);
    try {
      const data = await api(join ? "/invitations/accept" : "/organizations", {
        method: "POST",
        body: JSON.stringify(join ? { token: invite } : { name, slug }),
      });
      await onJoined(data.org_id || data.id);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="onboarding">
      <h1>Your equipment, organized.</h1>
      <p>Create a workspace for your organization, or accept an invitation.</p>
      {error && (
        <p role="alert" className="message error">
          {error}
        </p>
      )}
      <div className="setup-columns">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void act(false);
          }}
        >
          <h2>Create an organization</h2>
          <label>
            Name
            <input
              required
              minLength={3}
              maxLength={100}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <label>
            URL slug
            <input
              required
              pattern="[a-z0-9][a-z0-9-]{1,48}[a-z0-9]"
              value={slug}
              onChange={(e) => setSlug(e.target.value)}
            />
          </label>
          <button className="primary" disabled={busy}>
            Create workspace
          </button>
        </form>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void act(true);
          }}
        >
          <h2>Have an invitation?</h2>
          <label>
            Invitation token
            <input
              required
              minLength={64}
              maxLength={64}
              value={invite}
              onChange={(e) => setInvite(e.target.value)}
            />
          </label>
          <p>Sign in with the email address your organization invited.</p>
          <button className="secondary" disabled={busy}>
            Accept invitation
          </button>
        </form>
      </div>
    </section>
  );
}
export function Workspace({
  org,
  api,
  refresh,
  inventory = false,
}: {
  org: Org;
  api: API;
  refresh: () => Promise<void>;
  inventory?: boolean;
}) {
  const [name, setName] = useState(org.name),
    [timezone, setTimezone] = useState(org.timezone),
    [approval, setApproval] = useState(org.approval_required),
    [duration, setDuration] = useState(org.max_duration_hours);
  const [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [busy, setBusy] = useState(false),
    [assets, setAssets] = useState<any[]>([]),
    [csv, setCSV] = useState(""),
    [email, setEmail] = useState(""),
    [role, setRole] = useState("borrower"),
    [token, setToken] = useState("");
  const empty = {
    name: "",
    category: "",
    description: "",
    tag: "",
    location: "",
    icon: "package",
    enabled: true,
  };
  const [item, setItem] = useState(empty),
    [editing, setEditing] = useState(""),
    [showForm, setShowForm] = useState(false);
  const load = async () => {
    const data = await api(`/orgs/${org.id}/assets?include_disabled=true`);
    setAssets(data);
  };
  useEffect(() => {
    setName(org.name);
    setTimezone(org.timezone);
    setApproval(org.approval_required);
    setDuration(org.max_duration_hours);
    setShowForm(false);
    setError("");
    setNotice("");
    void load().catch((e) => setError(e.message));
  }, [org.id]);
  const act = async (action: () => Promise<void>) => {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await action();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const save = () =>
    act(async () => {
      await api(`/orgs/${org.id}/settings`, {
        method: "PUT",
        body: JSON.stringify({
          name,
          timezone,
          approval_required: approval,
          max_duration_hours: Number(duration),
        }),
      });
      await refresh();
      setNotice("Organization settings saved.");
    });
  const saveItem = () =>
    act(async () => {
      await api(`/orgs/${org.id}/assets${editing ? "/" + editing : ""}`, {
        method: editing ? "PUT" : "POST",
        body: JSON.stringify(item),
      });
      setShowForm(false);
      await load();
      setNotice("Inventory updated.");
    });
  const download = () =>
    act(async () => {
      const data = await api(`/orgs/${org.id}/export`);
      const url = URL.createObjectURL(
        new Blob([JSON.stringify(data, null, 2)], { type: "application/json" }),
      );
      const a = document.createElement("a");
      a.href = url;
      a.download = "commongear-export.json";
      a.click();
      URL.revokeObjectURL(url);
      setNotice("Organization export downloaded.");
    });
  return (
    <section className="workspace-settings">
      {error && (
        <p className="message error" role="alert">
          {error}
        </p>
      )}
      {notice && (
        <p className="message success" role="status">
          {notice}
        </p>
      )}
      {inventory ? (
        <>
          <div className="section-tools">
            <h2>Equipment inventory</h2>
            <button
              className="primary"
              onClick={() => {
                setItem(empty);
                setEditing("");
                setShowForm(true);
              }}
            >
              <Plus size={16} />
              Add item
            </button>
          </div>
          <p className="quiet">
            Pause an item to remove it from the catalog during maintenance.
            Existing reservations remain visible for manager follow-up.
          </p>
          {showForm && (
            <form
              className="settings-form"
              onSubmit={(e) => {
                e.preventDefault();
                void saveItem();
              }}
            >
              <h3>{editing ? "Edit equipment" : "New equipment"}</h3>
              <div className="form-grid">
                {(["name", "category", "tag", "location"] as const).map(
                  (field) => (
                    <label key={field}>
                      {field[0].toUpperCase() + field.slice(1)}
                      <input
                        required
                        value={item[field]}
                        onChange={(e) =>
                          setItem({ ...item, [field]: e.target.value })
                        }
                      />
                    </label>
                  ),
                )}
                <label>
                  Icon
                  <select
                    value={item.icon}
                    onChange={(e) => setItem({ ...item, icon: e.target.value })}
                  >
                    {[
                      "package",
                      "camera",
                      "audio",
                      "light",
                      "tripod",
                      "tent",
                      "drill",
                    ].map((icon) => (
                      <option key={icon}>{icon}</option>
                    ))}
                  </select>
                </label>
                <label className="check-label">
                  <input
                    type="checkbox"
                    checked={item.enabled}
                    onChange={(e) =>
                      setItem({ ...item, enabled: e.target.checked })
                    }
                  />
                  Available for borrowing
                </label>
              </div>
              <label>
                Description
                <textarea
                  maxLength={1500}
                  value={item.description}
                  onChange={(e) =>
                    setItem({ ...item, description: e.target.value })
                  }
                />
              </label>
              <div className="form-actions">
                <button
                  type="button"
                  className="secondary"
                  onClick={() => setShowForm(false)}
                >
                  Cancel
                </button>
                <button className="primary" disabled={busy}>
                  Save equipment
                </button>
              </div>
            </form>
          )}
          <div className="inventory-list">
            {assets.map((a) => (
              <article key={a.id}>
                <Package size={20} />
                <div>
                  <strong>{a.name}</strong>
                  <p>
                    {a.tag} · {a.location}
                  </p>
                </div>
                <span className="status">
                  {a.enabled ? "Active" : "Paused"}
                </span>
                <button
                  className="secondary small"
                  onClick={() => {
                    setEditing(a.id);
                    setItem({
                      name: a.name,
                      category: a.category,
                      description: a.description,
                      tag: a.tag,
                      location: a.location,
                      icon: a.icon,
                      enabled: a.enabled,
                    });
                    setShowForm(true);
                  }}
                >
                  Edit
                </button>
              </article>
            ))}
          </div>
          <details className="import-area">
            <summary>Import inventory from CSV</summary>
            <p>
              Use columns: name,category,description,tag,location,icon. Maximum
              100 rows and 12 KB.
            </p>
            <label>
              Choose CSV
              <input
                type="file"
                accept=".csv,text/csv"
                onChange={async (e) => {
                  const file = e.target.files?.[0];
                  if (!file) return;
                  if (file.size > 12000) {
                    setError("CSV must be under 12 KB.");
                    return;
                  }
                  setCSV(await file.text());
                }}
              />
            </label>
            {csv && (
              <>
                <label>
                  Review CSV
                  <textarea
                    rows={7}
                    value={csv}
                    onChange={(e) => setCSV(e.target.value)}
                  />
                </label>
                <button
                  className="primary"
                  disabled={busy}
                  onClick={() =>
                    void act(async () => {
                      const result = await api(
                        `/orgs/${org.id}/inventory/import`,
                        { method: "POST", body: JSON.stringify({ csv }) },
                      );
                      setCSV("");
                      await load();
                      setNotice(`${result.imported} items imported.`);
                    })
                  }
                >
                  <Upload size={16} />
                  Import inventory
                </button>
              </>
            )}
          </details>
        </>
      ) : (
        <>
          <form
            className="settings-form"
            onSubmit={(e) => {
              e.preventDefault();
              void save();
            }}
          >
            <h2>Borrowing rules</h2>
            <div className="form-grid">
              <label>
                Organization name
                <input
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>
              <label>
                Timezone
                <input
                  required
                  value={timezone}
                  onChange={(e) => setTimezone(e.target.value)}
                />
              </label>
              <label>
                Maximum reservation length (hours)
                <input
                  type="number"
                  min={1}
                  max={720}
                  value={duration}
                  onChange={(e) => setDuration(Number(e.target.value))}
                />
              </label>
              <label className="check-label">
                <input
                  type="checkbox"
                  checked={approval}
                  onChange={(e) => setApproval(e.target.checked)}
                />
                Require manager approval
              </label>
            </div>
            <button className="primary" disabled={busy}>
              Save settings
            </button>
          </form>
          <form
            className="settings-form"
            onSubmit={(e) => {
              e.preventDefault();
              void act(async () => {
                const result = await api(`/orgs/${org.id}/invitations`, {
                  method: "POST",
                  body: JSON.stringify({ email, role }),
                });
                setToken(result.token);
                setNotice(
                  "Invitation created. Share the token privately with the recipient.",
                );
              });
            }}
          >
            <h2>Invite a member</h2>
            <p>
              Invitations expire after seven days and can only be accepted by
              the named email address.
            </p>
            <div className="form-grid">
              <label>
                Email
                <input
                  type="email"
                  required
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                />
              </label>
              <label>
                Role
                <select value={role} onChange={(e) => setRole(e.target.value)}>
                  <option value="borrower">Borrower</option>
                  <option value="manager">Manager</option>
                </select>
              </label>
            </div>
            <button className="primary" disabled={busy}>
              Create invitation
            </button>
            {token && (
              <label>
                Private invitation token
                <textarea readOnly value={token} rows={3} />
              </label>
            )}
          </form>
          <div className="settings-form">
            <h2>Export organization data</h2>
            <p>
              Download equipment, reservations and their history. Exports may
              contain member identifiers. Database backups are handled
              separately.
            </p>
            <button
              className="secondary"
              disabled={busy}
              onClick={() => void download()}
            >
              <Download size={15} />
              Download JSON export
            </button>
          </div>
        </>
      )}
    </section>
  );
}
