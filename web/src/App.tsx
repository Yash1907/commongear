import { Workspace, Onboarding } from "./Workspace";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  Camera,
  Headphones,
  Lightbulb,
  Triangle,
  Drill,
  Mountain,
  Package,
  ArrowUpRight,
  ArrowRight,
  Search,
  Check,
  Clock,
  Plus,
  ChevronRight,
  LayoutGrid,
  CalendarDays,
  ClipboardList,
  Bell,
  RefreshCw,
  Menu,
  X,
  AlertCircle,
  Leaf,
  Settings,
} from "lucide-react";
type Org = {
  id: string;
  name: string;
  slug: string;
  role: string;
  approval_required: boolean;
  max_duration_hours: number;
  timezone: string;
};
type Asset = {
  id: string;
  name: string;
  category: string;
  description: string;
  tag: string;
  location: string;
  icon: string;
  available: boolean;
  overdue: boolean;
};
type Reservation = {
  id: string;
  asset_name: string;
  tag: string;
  borrower_name: string;
  starts_at: string;
  ends_at: string;
  status: string;
  offer_expires_at: string | null;
};
type Note = { id: number; message: string; created_at: string };
const icons: Record<string, typeof Camera> = {
  camera: Camera,
  audio: Headphones,
  light: Lightbulb,
  tripod: Triangle,
  tent: Mountain,
  drill: Drill,
};
const local = (date: Date) =>
  new Date(date.getTime() - date.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 16);
const initial = new Date(Date.now() + 86400000);
initial.setMinutes(0, 0, 0);
const when = (value: string) =>
  new Intl.DateTimeFormat(undefined, {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  }).format(new Date(value));
const label = (value: string) => value.replaceAll("_", " ");
export default function App() {
  const [demo, setDemo] = useState(true),
    [signedIn, setSignedIn] = useState(true),
    [authLoading, setAuthLoading] = useState(true),
    [person, setPerson] = useState("");
  const [identity, setIdentity] = useState("borrower"),
    [orgs, setOrgs] = useState<Org[]>([]),
    [orgID, setOrgID] = useState("");
  const [assets, setAssets] = useState<Asset[]>([]),
    [reservations, setReservations] = useState<Reservation[]>([]),
    [notes, setNotes] = useState<Note[]>([]);
  const [view, setView] = useState("equipment"),
    [selected, setSelected] = useState<Asset | null>(null),
    [query, setQuery] = useState(""),
    [category, setCategory] = useState("All equipment");
  const [start, setStart] = useState(local(initial)),
    [end, setEnd] = useState(local(new Date(initial.getTime() + 86400000)));
  const [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [loading, setLoading] = useState(false),
    [busy, setBusy] = useState(false),
    [nav, setNav] = useState(false);
  const requestVersion = useRef(0);
  const lastFocus = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (!selected) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setSelected(null);
        return;
      }
      if (event.key === "Tab") {
        const items = Array.from(
          document.querySelectorAll<HTMLElement>(
            ".drawer button:not(:disabled), .drawer a, .drawer input, .drawer select",
          ),
        );
        const first = items[0],
          last = items[items.length - 1];
        if (event.shiftKey && document.activeElement === first) {
          event.preventDefault();
          last?.focus();
        } else if (!event.shiftKey && document.activeElement === last) {
          event.preventDefault();
          first?.focus();
        }
      }
    };
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      lastFocus.current?.focus();
    };
  }, [selected?.id]);
  const selectAsset = (asset: Asset) => {
    lastFocus.current = document.activeElement as HTMLElement;
    setSelected(asset);
    setError("");
  };
  const org = orgs.find((o) => o.id === orgID),
    manager = org?.role === "manager" || org?.role === "owner";
  const api = useCallback(
    async (path: string, init: RequestInit = {}) => {
      const res = await fetch("/api" + path, {
        ...init,
        headers: {
          "Content-Type": "application/json",
          "X-Demo-User": identity,
          ...init.headers,
        },
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || "Request failed.");
      return data;
    },
    [identity],
  );
  useEffect(() => {
    void api("/config")
      .then((c) => {
        setDemo(c.demo);
        return api("/me");
      })
      .then((me) => {
        setSignedIn(true);
        setPerson(me.name);
      })
      .catch(() => setSignedIn(false))
      .finally(() => setAuthLoading(false));
  }, [api]);
  const refreshOrgs = async (id?: string) => {
    const data = await api("/organizations");
    setOrgs(data);
    if (id) setOrgID(id);
  };
  useEffect(() => {
    let active = true;
    api("/organizations")
      .then((data) => {
        if (active) {
          setOrgs(data);
          setOrgID((old) =>
            data.some((o: Org) => o.id === old)
              ? old
              : data.find((o: Org) => o.slug === "northlight")?.id ||
                data[0]?.id ||
                "",
          );
        }
      })
      .catch((e) => setError(e.message));
    return () => {
      active = false;
    };
  }, [api]);
  const reload = useCallback(async () => {
    if (!orgID) return;
    const version = ++requestVersion.current;
    setLoading(true);
    try {
      if (!start || !end || new Date(end) <= new Date(start))
        throw new Error("Return must be after pickup.");
      const params = new URLSearchParams({
        start: new Date(start).toISOString(),
        end: new Date(end).toISOString(),
      });
      const [a, r, n] = await Promise.all([
        api(`/orgs/${orgID}/assets?${params}`),
        api(
          `/orgs/${orgID}/reservations${manager && view === "manage" ? "?all=true" : ""}`,
        ),
        api(`/orgs/${orgID}/notifications`),
      ]);
      if (version !== requestVersion.current) return;
      setAssets(a);
      setReservations(r);
      setNotes(n);
      setSelected((old) =>
        old ? a.find((x: Asset) => x.id === old.id) || null : null,
      );
    } catch (e) {
      if (version === requestVersion.current) setError((e as Error).message);
    } finally {
      if (version === requestVersion.current) setLoading(false);
    }
  }, [api, orgID, start, end, manager, view]);
  useEffect(() => {
    setError("");
    void reload();
    return () => {
      requestVersion.current++;
    };
  }, [reload]);
  useEffect(() => {
    setAssets([]);
    setReservations([]);
    setNotes([]);
    setSelected(null);
    setCategory("All equipment");
    setQuery("");
    setNotice("");
    setError("");
  }, [orgID]);
  const chooseView = (v: string) => {
    setView(v);
    setSelected(null);
    setNav(false);
    setNotice("");
    setError("");
  };
  const book = async (waitlist = false) => {
    if (!selected || busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const body = {
        asset_id: selected.id,
        start: new Date(start).toISOString(),
        end: new Date(end).toISOString(),
        waitlist,
      };
      const fingerprint = JSON.stringify({ orgID, identity, ...body });
      const storageKey = "commongear-request";
      let key = crypto.randomUUID();
      try {
        const saved = JSON.parse(sessionStorage.getItem(storageKey) || "null");
        if (saved?.fingerprint === fingerprint) key = saved.key;
        else
          sessionStorage.setItem(
            storageKey,
            JSON.stringify({ key, fingerprint }),
          );
      } catch {
        /* storage may be disabled */
      }
      const result = await api(`/orgs/${orgID}/reservations`, {
        method: "POST",
        headers: { "Idempotency-Key": key },
        body: JSON.stringify(body),
      });
      try {
        sessionStorage.removeItem(storageKey);
      } catch {
        /* storage may be disabled */
      }
      setNotice(
        result.replayed
          ? "Your existing reservation was recovered."
          : waitlist
            ? "You joined the waitlist. Check My reservations for an offer."
            : org?.approval_required
              ? "Request sent. A manager will review your reservation."
              : "Reserved. Your equipment will be waiting for you.",
      );
      setSelected(null);
      setView("reservations");
      await reload();
    } catch (e) {
      setError((e as Error).message);
      await reload();
    } finally {
      setBusy(false);
    }
  };
  const transition = async (id: string, action: string) => {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await api(`/orgs/${orgID}/reservations/${id}/${action}`, {
        method: "POST",
        body: "{}",
      });
      setNotice("Reservation updated.");
      await reload();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const filtered = assets.filter(
    (a) =>
      (category === "All equipment" || a.category === category) &&
      (a.name + " " + a.tag + " " + a.description)
        .toLowerCase()
        .includes(query.toLowerCase()),
  );
  if (authLoading)
    return (
      <div className="login-shell">
        <Package size={36} />
        <p>Opening CommonGear…</p>
      </div>
    );
  if (!demo && !signedIn)
    return (
      <div className="login-shell">
        <Package size={40} />
        <h1>
          Good equipment.
          <br />
          Great possibilities.
        </h1>
        <p>Sign in to borrow equipment or manage your organization.</p>
        <a className="primary" href="/auth/login">
          Sign in securely
          <ArrowRight size={18} />
        </a>
      </div>
    );
  const invalid = !start || !end || new Date(end) <= new Date(start);
  return (
    <div className="app">
      <a className="skip" href="#main">
        Skip to content
      </a>
      <aside
        inert={selected !== null}
        className={"sidebar " + (nav ? "open" : "")}
      >
        <a
          href="#"
          className="brand"
          onClick={(e) => {
            e.preventDefault();
            chooseView("equipment");
          }}
        >
          <span className="brand-mark">
            <Package size={22} />
          </span>
          CommonGear<span className="brand-dot">.</span>
        </a>
        <button
          className="mobile-close icon-button"
          aria-label="Close navigation"
          onClick={() => setNav(false)}
        >
          <X />
        </button>
        <div className="workspace">
          <div className="org-symbol">
            <Camera size={18} />
          </div>
          <label htmlFor="org">Your organization</label>
          <select
            id="org"
            value={orgID}
            onChange={(e) => setOrgID(e.target.value)}
          >
            {orgs.map((o) => (
              <option key={o.id} value={o.id}>
                {o.name}
              </option>
            ))}
          </select>
        </div>
        <nav aria-label="Main navigation">
          {[
            ["equipment", "Equipment", LayoutGrid],
            ["reservations", "My reservations", CalendarDays],
            ...(manager
              ? [
                  ["manage", "Manage loans", ClipboardList],
                  ["inventory", "Inventory", Package],
                  ["settings", "Settings", Settings],
                ]
              : []),
            ["updates", "Updates", Bell],
          ].map(([v, title, Icon]) => (
            <button
              key={v as string}
              className={view === v ? "active" : ""}
              onClick={() => chooseView(v as string)}
            >
              <Icon size={19} />
              {title as string}
              {v === "updates" && notes.length > 0 && (
                <span className="nav-count">{notes.length}</span>
              )}
            </button>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="shared-note">
            <Leaf size={20} />
            <strong>
              More possibility.
              <br />
              Less stuff.
            </strong>
            <p>
              Good equipment deserves
              <br />
              to be shared.
            </p>
          </div>
          <div className="identity">
            <span className="avatar">
              {identity === "manager"
                ? "SR"
                : identity === "jordan"
                  ? "JL"
                  : "AM"}
            </span>
            <div>
              <strong>{person || "Member"}</strong>
              <small>{manager ? "Equipment manager" : "Club member"}</small>
            </div>
          </div>
        </div>
      </aside>
      <div className="main-shell" inert={selected !== null}>
        <div className="demo-strip">
          {demo ? (
            <>
              <span>
                <span className="live-dot" />
                Interactive demo · Synthetic organizations and equipment
              </span>
              <label>
                Try as{" "}
                <select
                  aria-label="Demo identity"
                  value={identity}
                  onChange={(e) => {
                    setIdentity(e.target.value);
                    setView("equipment");
                  }}
                >
                  <option value="borrower">Alex · borrower</option>
                  <option value="jordan">Jordan · borrower</option>
                  <option value="manager">Sam · manager</option>
                </select>
              </label>
            </>
          ) : (
            <>
              <span>Equipment lending · Organization workspace</span>
              <button
                onClick={() =>
                  void fetch("/auth/logout", { method: "POST" }).then(() =>
                    window.location.reload(),
                  )
                }
              >
                Sign out
              </button>
            </>
          )}
        </div>
        <header className="topbar">
          <div>
            <button
              className="mobile-menu icon-button"
              aria-label="Open navigation"
              onClick={() => setNav(true)}
            >
              <Menu />
            </button>
            <span>{org?.name || "Your workspace"}</span>
            <ChevronRight size={14} />
            <strong>
              {view === "equipment"
                ? "Equipment"
                : view === "manage"
                  ? "Manage loans"
                  : view === "updates"
                    ? "Updates"
                    : view === "inventory"
                      ? "Inventory"
                      : view === "settings"
                        ? "Settings"
                        : "My reservations"}
            </strong>
          </div>
          <button
            className="icon-button"
            aria-label="Refresh data"
            onClick={() => {
              setError("");
              void reload();
            }}
          >
            <RefreshCw size={18} className={loading ? "spinning" : ""} />
          </button>
        </header>
        <main id="main" tabIndex={-1}>
          <div className="page-heading">
            <div>
              <h1>
                {view === "equipment"
                  ? "Make something happen."
                  : view === "manage"
                    ? "Keep good things moving."
                    : view === "updates"
                      ? "You’re up to date."
                      : view === "inventory"
                        ? "A place for every piece."
                        : view === "settings"
                          ? "Make it your own."
                          : "Your next good idea, reserved."}
              </h1>
              <p>
                {view === "equipment"
                  ? "Find the gear. Pick your dates. Bring your idea to life."
                  : view === "manage"
                    ? "Review requests and manage equipment handoffs."
                    : view === "updates"
                      ? "Reservation updates from your organization."
                      : view === "inventory"
                        ? "Maintain the equipment your members share."
                        : view === "settings"
                          ? "Your organization, your borrowing rules."
                          : "Everything you’ve booked, all in one place."}
              </p>
            </div>
            <div className="heading-stamp">
              <Package size={20} />
              <span>
                Shared equipment.
                <br />
                <strong>In good hands.</strong>
              </span>
            </div>
          </div>
          {error && (
            <div className="message error" role="alert">
              <AlertCircle size={18} />
              <span>{error}</span>
              <button aria-label="Dismiss error" onClick={() => setError("")}>
                <X size={16} />
              </button>
            </div>
          )}
          {notice && (
            <div className="message success" role="status">
              <Check size={18} />
              {notice}
            </div>
          )}
          {!org && <Onboarding api={api} onJoined={refreshOrgs} />}
          {org && (view === "settings" || view === "inventory") && (
            <Workspace
              org={org}
              api={api}
              refresh={() => refreshOrgs()}
              inventory={view === "inventory"}
            />
          )}
          {org && view === "equipment" && (
            <>
              <section className="date-bar" aria-label="Reservation dates">
                <div className="date-intro">
                  <CalendarDays size={21} />
                  <div>
                    <strong>When do you need it?</strong>
                    <small>Availability updates for your dates.</small>
                  </div>
                </div>
                <label>
                  Pick up
                  <input
                    type="datetime-local"
                    value={start}
                    onChange={(e) => setStart(e.target.value)}
                  />
                </label>
                <ArrowRight className="date-arrow" size={18} />
                <label>
                  Return
                  <input
                    type="datetime-local"
                    value={end}
                    onChange={(e) => setEnd(e.target.value)}
                  />
                </label>
              </section>
              {invalid && (
                <p role="alert" className="inline-error">
                  Return must be after pickup.
                </p>
              )}
              <div className="catalog-tools">
                <div className="tabs" aria-label="Equipment categories">
                  {[
                    "All equipment",
                    ...new Set(assets.map((a) => a.category)),
                  ].map((c) => (
                    <button
                      key={c}
                      aria-pressed={category === c}
                      className={category === c ? "selected" : ""}
                      onClick={() => setCategory(c)}
                    >
                      {c}
                    </button>
                  ))}
                </div>
                <label className="search">
                  <Search size={17} />
                  <input
                    aria-label="Search equipment"
                    placeholder="Search equipment"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                  />
                </label>
              </div>
              <div className="catalog-info">
                <span>
                  {filtered.length} {filtered.length === 1 ? "item" : "items"}{" "}
                  to make it yours
                </span>
                <span>
                  <span className="availability-dot" />
                  Availability for selected dates
                </span>
              </div>
              <div className="equipment-grid" aria-busy={loading}>
                {filtered.map((a, i) => {
                  const Icon = icons[a.icon] || Package;
                  return (
                    <article key={a.id} className="equipment">
                      <button
                        className={"equipment-visual visual-" + a.icon}
                        aria-label={"View " + a.name}
                        onClick={() => {
                          selectAsset(a);
                        }}
                      >
                        <span className="asset-tag">{a.tag}</span>
                        <Icon size={98} strokeWidth={1.05} />
                        <span className="visual-caption">COMMON / GEAR</span>
                        <span className="open-item">
                          <ArrowUpRight size={19} />
                        </span>
                      </button>
                      <div className="equipment-copy">
                        <div>
                          <span className="category">{a.category}</span>
                          <span
                            className={
                              "availability " +
                              (!a.available || a.overdue ? "unavailable" : "")
                            }
                          >
                            <span />
                            {a.overdue
                              ? "Return overdue"
                              : a.available
                                ? "Available"
                                : "Reserved"}
                          </span>
                        </div>
                        <h2>
                          <button
                            onClick={() => {
                              selectAsset(a);
                            }}
                          >
                            {a.name}
                          </button>
                        </h2>
                        <p>{a.location}</p>
                        <button
                          className="text-button"
                          onClick={() => {
                            selectAsset(a);
                          }}
                        >
                          {a.available && !a.overdue
                            ? "Reserve equipment"
                            : "View availability"}
                          <ArrowRight size={16} />
                        </button>
                      </div>
                    </article>
                  );
                })}
              </div>
              {!filtered.length && !loading && (
                <div className="empty">
                  <Search size={32} />
                  <h2>No equipment found</h2>
                  <p>Try a different name or category.</p>
                  <button
                    onClick={() => {
                      setQuery("");
                      setCategory("All equipment");
                    }}
                  >
                    Clear filters
                  </button>
                </div>
              )}
              <div className="catalog-footer">
                <span>
                  Borrow thoughtfully. Return ready for the next person.
                </span>
                <span>
                  {org?.approval_required
                    ? "Manager approval required"
                    : "Self-service reservations"}{" "}
                  · Up to {Math.round((org?.max_duration_hours || 168) / 24)}{" "}
                  days
                </span>
              </div>
            </>
          )}
          {(view === "reservations" || view === "manage") && (
            <div className="reservation-list">
              {reservations.map((r) => (
                <article
                  className="reservation"
                  data-testid={"reservation-" + r.id}
                  key={r.id}
                >
                  <span className="reservation-icon">
                    <Package size={24} />
                  </span>
                  <div className="reservation-main">
                    <span className="category">
                      {r.tag}
                      {view === "manage" ? " · " + r.borrower_name : ""}
                    </span>
                    <h2>{r.asset_name}</h2>
                    <p>
                      {when(r.starts_at)} <span>→</span> {when(r.ends_at)}
                    </p>
                    {r.status === "offered" && (
                      <p className="offer-time">
                        Accept by {when(r.offer_expires_at!)}
                      </p>
                    )}
                  </div>
                  <span className={"status status-" + r.status}>
                    {label(r.status)}
                  </span>
                  <div className="reservation-actions">
                    {r.status === "offered" && view !== "manage" && (
                      <button
                        className="primary small"
                        disabled={busy}
                        onClick={() => transition(r.id, "accept")}
                      >
                        Accept offer
                      </button>
                    )}
                    {["pending", "confirmed", "waitlisted", "offered"].includes(
                      r.status,
                    ) && (
                      <button
                        className="secondary small"
                        disabled={busy}
                        onClick={() => transition(r.id, "cancel")}
                      >
                        Cancel
                      </button>
                    )}
                    {manager && view === "manage" && r.status === "pending" && (
                      <button
                        className="primary small"
                        disabled={busy}
                        onClick={() => transition(r.id, "approve")}
                      >
                        Approve
                      </button>
                    )}
                    {manager &&
                      view === "manage" &&
                      r.status === "confirmed" && (
                        <button
                          className="primary small"
                          disabled={busy}
                          onClick={() => transition(r.id, "checkout")}
                        >
                          Check out
                        </button>
                      )}
                    {manager &&
                      view === "manage" &&
                      r.status === "checked_out" && (
                        <button
                          className="primary small"
                          disabled={busy}
                          onClick={() => transition(r.id, "return")}
                        >
                          Record return
                        </button>
                      )}
                  </div>
                </article>
              ))}
              {!reservations.length && !loading && (
                <div className="empty">
                  <CalendarDays size={36} />
                  <h2>
                    {view === "manage"
                      ? "No loans to manage yet"
                      : "Your next project starts here"}
                  </h2>
                  <p>
                    Choose equipment and dates to make your first reservation.
                  </p>
                  <button
                    className="primary"
                    onClick={() => chooseView("equipment")}
                  >
                    Explore equipment
                    <ArrowRight size={16} />
                  </button>
                </div>
              )}
            </div>
          )}
          {view === "updates" && (
            <div className="notification-list">
              {notes.map((n) => (
                <article key={n.id}>
                  <Bell size={20} />
                  <div>
                    <strong>{n.message}</strong>
                    <p>{when(n.created_at)}</p>
                  </div>
                </article>
              ))}
              {!notes.length && (
                <div className="empty">
                  <Bell size={32} />
                  <h2>No updates yet</h2>
                  <p>
                    Booking confirmations and waitlist offers will appear here.
                  </p>
                </div>
              )}
              <p className="quiet">
                Updates are delivered by a background worker. Refresh to see new
                messages.
              </p>
            </div>
          )}
          <footer className="page-footer">
            <span>CommonGear</span>
            <span>A little less ownership. A lot more possibility.</span>
          </footer>
        </main>
      </div>
      {selected && (
        <div className="drawer-layer">
          <button
            className="drawer-scrim"
            aria-label="Close equipment details"
            onClick={() => setSelected(null)}
          />
          <section
            className="drawer"
            role="dialog"
            aria-modal="true"
            aria-labelledby="drawer-title"
          >
            <button
              className="drawer-close icon-button"
              aria-label="Close equipment details"
              onClick={() => setSelected(null)}
              autoFocus
            >
              <X />
            </button>
            <span className="category">
              {selected.category} · {selected.tag}
            </span>
            <h2 id="drawer-title">{selected.name}</h2>
            <p>{selected.description}</p>
            <div className="detail-location">
              <Package size={18} />
              {selected.location}
            </div>
            <div className="booking-summary">
              <h3>Your reservation</h3>
              <dl>
                <div>
                  <dt>Pick up</dt>
                  <dd>
                    {start
                      ? when(new Date(start).toISOString())
                      : "Choose a date"}
                  </dd>
                </div>
                <div>
                  <dt>Return</dt>
                  <dd>
                    {end ? when(new Date(end).toISOString()) : "Choose a date"}
                  </dd>
                </div>
                <div>
                  <dt>Approval</dt>
                  <dd>
                    {org?.approval_required
                      ? "Manager review"
                      : "Instant confirmation"}
                  </dd>
                </div>
              </dl>
              <p>
                Dates shown in your device’s timezone. Organization timezone:{" "}
                {org?.timezone}.
              </p>
            </div>
            {error && (
              <div className="message error" role="alert">
                {error}
              </div>
            )}
            {selected.overdue && (
              <p className="inline-error">
                This item has not been returned. A manager must confirm
                availability.
              </p>
            )}
            <button
              className="primary reserve-button"
              disabled={busy || invalid}
              onClick={() => book(!selected.available || selected.overdue)}
            >
              {busy
                ? "Saving…"
                : selected.available && !selected.overdue
                  ? "Confirm reservation"
                  : "Join waitlist"}
              <ArrowRight size={18} />
            </button>
            <p className="drawer-footnote">
              {selected.available
                ? "You can cancel from My reservations."
                : "An offer appears in My reservations when a matching slot opens. Offers expire after at most 30 minutes."}
            </p>
          </section>
        </div>
      )}
    </div>
  );
}
