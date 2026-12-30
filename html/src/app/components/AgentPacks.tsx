import { useState, useEffect } from "react";
import { Boxes } from "lucide-react";
import { EventSourceParserStream } from "eventsource-parser/stream";
import { apiRequest, fetchAPI } from "../utils/api";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogTrigger,
} from "./ui/dialog";
import { TooltipIconButton } from "./ui/tooltip-icon-button";

const base = "/api/pro/ai/";
const btn =
  "rounded-lg border border-border bg-card px-3 py-2 text-sm hover:bg-accent disabled:opacity-50";
const primary =
  "rounded-lg bg-primary text-primary-foreground px-4 py-2 font-medium disabled:opacity-50";
const field =
  "min-w-0 rounded-lg border border-border bg-background p-2 text-sm";
const box = "rounded-xl border border-border p-4 space-y-3";
type Props = {
  project: number;
  ru: boolean;
  refresh: (id: number) => Promise<void>;
};
type Role = { ID: string; Name: string; Prompt: string; Soul: string };
type Roles = { Project: number; Version: number; Roles: Role[] };
type Entry = {
  ID: number;
  Kind: string;
  Agent: string;
  Text: string;
  CreatedAt: string;
};
type Item = {
  Name: string;
  Version: string;
  Source: string;
  Description: string;
  Author: string;
  License: string;
  Category: string;
};
type Plan = Item & {
  Memory?: { Kind: string; Text: string }[];
  Rules: string;
  Agents: (Role & {
    Parent: string;
    Tools: string[];
    Skills: string[];
    Model: string;
  })[];
  Skills: { ID: string; Markdown: string }[];
  Workflows: { ID: string; Definition: { name: string } }[];
};
type Review = { plan: Plan; hash: string };
type Change = { before: Roles; after: Roles; hash: string };
type Message = { role: "user" | "assistant"; content: string };
type Input = {
  Source?: string;
  IncludeMemory?: boolean;
  Archive?: string;
  Project?: number;
  Plan?: Plan;
};
const post = <T,>(action: string, data: unknown) =>
  apiRequest<T>(base + "packs/" + action, String, {
    method: "POST",
    body: JSON.stringify(data),
  });
async function chat(connection: string, model: string, messages: Message[]) {
  const res = await fetchAPI(base + "connections/" + connection + "/chat", {
    method: "POST",
    body: JSON.stringify({ model, messages }),
  });
  if (!res.ok || !res.body)
    throw Error((await res.json().catch(() => null))?.error || res.statusText);
  const stream = res.body
    .pipeThrough(new TextDecoderStream())
    .pipeThrough(new EventSourceParserStream())
    .getReader();
  let output = "";
  for (;;) {
    const { value, done } = await stream.read();
    if (done) throw Error("Incomplete response");
    if (value.data === "[DONE]") return output;
    const chunk = JSON.parse(value.data);
    if (chunk.error) throw Error(chunk.error.message || chunk.error);
    output += chunk.choices?.[0]?.delta?.content || "";
  }
}
const instruction = `You design Cavitate teams. Reply in the user's language. Ask a short clarification in plain text if necessary. Otherwise return only JSON in this schema:
{"Format":1,"Compatibility":"agent-pack-v1","Name":"Team","Version":"1.0.0","Author":"","Description":"goal","License":"","Category":"","Rules":"shared instructions","Agents":[{"ID":"main","Name":"Coordinator","Parent":"","Prompt":"delegate to worker","Model":"","Skills":[],"Tools":[]},{"ID":"worker","Parent":"main","Name":"Specialist","Prompt":"duties","Model":"","Tools":["MCP Blender"],"Skills":["check"]}],"Skills":[{"ID":"check","Markdown":"---\\nname: check\\ndescription: Verification\\n---\\n\\nInstructions"}],"Workflows":[{"ID":"work","Owner":"main","Definition":{"name":"Task","nodes":[{"id":"start","kind":"start","x":0,"y":0},{"id":"do","kind":"agent","agentId":"worker","prompt":"Return JSON","x":260,"y":0},{"id":"end","kind":"result","x":520,"y":0}],"edges":[{"source":"start","target":"do"},{"source":"do","target":"end"}]}}]}
Adapt this example, use short ascii IDs, one root main, unique IDs. Include appropriate skills and workflow. Suggest missing tools by name only. No URLs, paths, credentials, commands or executable plugins. Never claim installation.`;
export function AgentPacks(props: Props) {
  const [open, setOpen] = useState(location.hash === "#agent-store");
  useEffect(() => {
    const sync = () => setOpen(location.hash === "#agent-store");
    window.addEventListener("hashchange", sync);
    return () => window.removeEventListener("hashchange", sync);
  }, []);
  function set(value: boolean) {
    setOpen(value);
    if (value) location.hash = "agent-store";
    else if (location.hash === "#agent-store")
      window.history.replaceState(
        window.history.state,
        "",
        location.pathname + location.search,
      );
  }
  return (
    <Dialog open={open} onOpenChange={set}>
      <DialogTrigger asChild>
        <TooltipIconButton label="Agent Store · Agent Builder">
          <Boxes />
        </TooltipIconButton>
      </DialogTrigger>
      <DialogContent className="w-screen max-w-none sm:max-w-none rounded-none border-0 h-dvh max-h-dvh grid-rows-[auto_minmax(0,1fr)] overflow-hidden px-[max(1rem,calc((100vw-64rem)/2))]">
        <div>
          <DialogTitle>Agent Store · Agent Builder</DialogTitle>
          <DialogDescription>
            {props.ru
              ? "Команды и общая память проекта"
              : "Teams and shared project memory"}
          </DialogDescription>
        </div>
        {open && (
          <Panel
            {...props}
            refresh={async (id) => {
              await props.refresh(id);
              if (id !== props.project) set(false);
            }}
            key={props.project}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
function Panel({ project, ru, refresh }: Props) {
  const t = (a: string, b: string) => (ru ? a : b);
  const [mode, tab] = useState("Agent Store"),
    [error, fail] = useState(""),
    [busy, wait] = useState(false);
  const [url, link] = useState(""),
    [catalog, setCatalog] = useState(
      () => localStorage.getItem("cavitate.pack.catalog") || "",
    ),
    [items, list] = useState<Item[]>([]);
  const [inventory, stock] = useState<{
    tools: string[];
    source: string;
    version: string;
  }>({ tools: [], source: "", version: "" });
  const [connections, setConnections] = useState<
      { id: number; name: string }[]
    >([]),
    [connection, select] = useState(""),
    [models, setModels] = useState<string[]>([]),
    [model, choose] = useState("");
  const [mapped, map] = useState<Record<string, string>>({});
  const [review, show] = useState<Review>(),
    [input, save] = useState<Input>({}),
    [old, compare] = useState<Plan>();
  const [messages, history] = useState<Message[]>([]),
    [goal, write] = useState(""),
    [edit, editing] = useState<Roles>(),
    [change, proposal] = useState<Change>(),
    [undo, backup] = useState<Roles>();
  const [log, entries] = useState<Entry[]>([]),
    [note, setNote] = useState(""),
    [test, result] = useState(""),
    [installed, created] = useState(0);
  const memory = base + "projects/" + project + "/team-memory";
  const store = mode === "Agent Store",
    builder = mode === "Agent Builder",
    exporting = mode === "Export";
  async function run(fn: () => Promise<void>) {
    wait(true);
    fail("");
    try {
      await fn();
    } catch (e) {
      fail(String(e));
    } finally {
      wait(false);
    }
  }
  useEffect(() => {
    void run(async () => {
      const c = await apiRequest<{
        connections: { id: number; name: string }[];
      }>(base + "connections", String);
      setConnections(c.connections);
      const data = await post<typeof inventory>("inventory", {
        Project: project,
      });
      stock({ ...data, tools: data.tools || [] });
    });
  }, [project]);
  async function preview(data: Input, baseline?: Plan) {
    show(undefined);
    compare(baseline);
    map({});
    created(0);
    result("");
    const r = await post<Review>("preview", data);
    save(data);
    show(r);
    requestAnimationFrame(() =>
      document
        .getElementById("agent-pack-review")
        ?.scrollIntoView({ block: "start" }),
    );
  }
  async function switchTab(name: string) {
    tab(name);
    show(undefined);
    editing(undefined);
    proposal(undefined);
    history([]);
    result("");
    created(0);
    compare(undefined);
    if (name === "Export") await preview({ Project: project });
    if (name === "Memory") {
      editing((await post<Change>("roles", { Project: project })).before);
      entries(await apiRequest<Entry[]>(memory, String));
    }
  }
  async function record(Kind: string, Text = "", Agent = "") {
    entries(
      await apiRequest<Entry[]>(memory, String, {
        method: "POST",
        body: JSON.stringify({ Kind, Text, Agent, Confirm: true }),
      }),
    );
    setNote("");
  }
  async function ask() {
    const context = edit
      ? 'Only edit Name, Prompt, Soul. Return JSON {"Roles":[...]} preserving all IDs and order, or ask for clarification. Current roles: ' +
        JSON.stringify(edit.Roles)
      : instruction +
        " Available tool names in reference project: " +
        JSON.stringify(inventory.tools) +
        " Model choices: " +
        JSON.stringify(models);
    const next: Message[] = [...messages, { role: "user", content: goal }];
    const answer = await chat(connection, model, [
      { ...next[0], content: context + "\nUser request: " + next[0].content },
      ...next.slice(1),
    ]);
    history([...next, { role: "assistant", content: answer }]);
    write("");
    show(undefined);
    proposal(undefined);
    const json = answer
      .trim()
      .replace(/^```(?:json)?/i, "")
      .replace(/```$/, "")
      .trim();
    if (!json.startsWith("{")) return;
    const data = JSON.parse(json);
    if (edit) {
      proposal(await post<Change>("roles", { ...edit, Roles: data.Roles }));
      return;
    }
    await preview({ Plan: data });
  }
  async function apply() {
    if (!change) return;
    const x = await post<Change>("roles", {
      ...change.after,
      Confirm: change.hash,
    });
    backup(x.before);
    editing(x.after);
    proposal(undefined);
    history([]);
    await refresh(project);
  }
  async function install() {
    if (!review) return;
    const Bindings =
      connection && model
        ? Object.fromEntries(
            review.plan.Agents.map((a) => [
              a.ID,
              { Connection: connection, Model: mapped[a.ID] || model },
            ]),
          )
        : {};
    const x = await post<{ id: number }>("install", {
      ...input,
      Confirm: review.hash,
      Bindings,
    });
    created(x.id);
    if (builder && model) await simulate();
  }
  async function simulate() {
    if (!review) return;
    const answers: string[] = [];
    for (const a of review.plan.Agents.slice(0, 6)) {
      const skills =
        review.plan.Skills?.filter((k) => a.Skills?.includes(k.ID)).map(
          (k) => k.Markdown,
        ) || [];
      const answer = await chat(connection, mapped[a.ID] || model, [
        {
          role: "user",
          content: JSON.stringify({
            rules: review.plan.Rules,
            role: a.Name,
            prompt: a.Prompt,
            skills,
            task:
              "Dry run only. Propose one safe first step, missing dependencies and one improvement. No tools. Answer briefly. " +
              (ru ? "По-русски." : "In English."),
          }),
        },
      ]);
      answers.push(a.Name + " · " + answer);
      result(answers.join("\n\n"));
    }
  }
  async function download() {
    const r = await fetchAPI(base + "packs/download", {
      method: "POST",
      body: JSON.stringify({ ...input, Confirm: review?.hash }),
    });
    if (!r.ok) throw Error(await r.text());
    const a = document.createElement("a");
    a.href = URL.createObjectURL(await r.blob());
    a.download = "agent.cavitate";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 3000);
  }
  const p = review?.plan;
  const labels: Record<string, string> = {
    Memory: t("Память", "Memory"),
    Export: t("Экспорт", "Export"),
  };
  return (
    <div className="min-h-0 flex flex-col gap-3 text-sm">
      <nav className="flex flex-wrap gap-2">
        {["Agent Store", "Agent Builder", "Export", "Memory"].map((x) => (
          <button
            key={x}
            className={mode === x ? primary : btn}
            disabled={busy || (!project && !!labels[x])}
            onClick={() => run(() => switchTab(x))}
          >
            {labels[x] || x}
          </button>
        ))}
      </nav>
      {error && (
        <p role="alert" className="text-destructive break-words">
          {error}
        </p>
      )}
      {busy && <progress className="w-full" />}
      <fieldset
        disabled={busy}
        className="min-h-0 min-w-0 overflow-y-auto space-y-4 pb-6 pr-2"
      >
        {store && (
          <>
            <section className={box}>
              <div className="flex flex-wrap gap-2">
                <input
                  className={field + " flex-1"}
                  placeholder="https://github.com/owner/repo"
                  value={url}
                  onChange={(e) => link(e.target.value)}
                />
                <button
                  className={primary}
                  disabled={!url}
                  onClick={() => run(() => preview({ Source: url }))}
                >
                  {t("Проверить GitHub", "Preview GitHub")}
                </button>
              </div>
              <label className="block">
                .cavitate{" "}
                <input
                  type="file"
                  accept=".cavitate"
                  className="max-w-full"
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (file)
                      void run(async () => {
                        if (file.size > 2097152) throw Error("2 MiB max");
                        const reader = new FileReader();
                        const Archive = await new Promise<string>(
                          (resolve, reject) => {
                            reader.onload = () =>
                              resolve(String(reader.result).split(",")[1]);
                            reader.onerror = reject;
                            reader.readAsDataURL(file);
                          },
                        );
                        await preview({ Archive });
                      });
                  }}
                />
              </label>
              {inventory.source && (
                <button
                  className={btn}
                  onClick={() =>
                    run(async () =>
                      preview(
                        {
                          Source: inventory.source.replace(
                            /\/releases\/(tag|download)\/.+$/,
                            "/releases/latest",
                          ),
                        },
                        (await post<Review>("preview", { Project: project }))
                          .plan,
                      ),
                    )
                  }
                >
                  {t("Проверить обновления", "Check updates")} ·{" "}
                  {inventory.version}
                </button>
              )}
              <div className="flex gap-2">
                <input
                  className={field + " flex-1"}
                  placeholder="GitHub · catalog.json"
                  value={catalog}
                  onChange={(e) => setCatalog(e.target.value)}
                />
                <button
                  disabled={!catalog}
                  className={btn}
                  onClick={() =>
                    run(async () => {
                      list(
                        (await post<Item[]>("catalog", { Source: catalog })) ||
                          [],
                      );
                      localStorage.setItem("cavitate.pack.catalog", catalog);
                    })
                  }
                >
                  {t("Загрузить каталог", "Load catalog")}
                </button>
              </div>
            </section>
            <div className="grid gap-3 sm:grid-cols-2">
              {[
                {
                  Name: "3D Studio",
                  Version: "1.0.0",
                  Category: "Blender",
                  Source: "builtin:studio",
                  Description: "Coordinator → Designer → Reviewer",
                  Author: "Cavitate",
                  License: "Apache-2.0",
                },
                ...items,
              ].map((x, i) => (
                <button
                  key={i}
                  className={box + " text-left hover:bg-accent"}
                  onClick={() => run(() => preview({ Source: x.Source }))}
                >
                  <strong>
                    {x.Name} · {x.Version}
                  </strong>
                  <div>
                    {x.Category} · {x.Author} · {x.License}
                  </div>
                  <p>{x.Description}</p>
                  <small className="break-all">{x.Source}</small>
                </button>
              ))}
            </div>
          </>
        )}
        {(builder || (store && p)) && (
          <section className={box}>
            <div className="flex flex-wrap gap-2">
              <select
                className={field}
                value={connection}
                onChange={(e) => {
                  const id = e.target.value;
                  select(id);
                  setModels([]);
                  choose("");
                  map({});
                  if (id)
                    void run(async () =>
                      setModels(
                        await apiRequest<string[]>(
                          base + "connections/" + id + "/models",
                          String,
                        ),
                      ),
                    );
                }}
              >
                <option value="">
                  {t("Подключение модели", "Model connection")}
                </option>
                {connections.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.name}
                  </option>
                ))}
              </select>
              <select
                className={field}
                value={model}
                onChange={(e) => choose(e.target.value)}
              >
                <option value="">
                  {t("Модель по умолчанию", "Default model")}
                </option>
                {models.map((m) => (
                  <option key={m}>{m}</option>
                ))}
              </select>
            </div>
            {builder && (
              <>
                {project > 0 && (
                  <button
                    className={btn}
                    onClick={() =>
                      run(async () => {
                        editing(
                          edit
                            ? undefined
                            : (
                                await post<Change>("roles", {
                                  Project: project,
                                })
                              ).before,
                        );
                        history([]);
                        show(undefined);
                        proposal(undefined);
                      })
                    }
                  >
                    {edit
                      ? t("Создать новую команду", "Create new team")
                      : t(
                          "Изменить роли текущей команды",
                          "Edit current roles",
                        )}
                  </button>
                )}
                {undo && (
                  <button
                    className={btn}
                    onClick={() =>
                      run(async () => {
                        editing(undo);
                        proposal(await post<Change>("roles", undo));
                      })
                    }
                  >
                    {t("Предпросмотр отката", "Preview undo")}
                  </button>
                )}
                {messages.map((x, i) => (
                  <div key={i} className="whitespace-pre-wrap break-words">
                    {x.content.includes('"Agents"') ||
                    x.content.includes('"Roles"') ? (
                      <details>
                        <summary>JSON</summary>
                        {x.content}
                      </details>
                    ) : (
                      x.content
                    )}
                  </div>
                ))}
                <textarea
                  className={field + " w-full"}
                  rows={3}
                  placeholder={t(
                    "Например, создай команду для 3D-моделирования в Blender",
                    "Create a team for 3D modeling in Blender",
                  )}
                  value={goal}
                  onChange={(e) => write(e.target.value)}
                />
                <p>
                  {edit
                    ? t(
                        "Модель получит имена и инструкции текущей команды.",
                        "Model receives current names and instructions.",
                      )
                    : t(
                        "Модель получит названия инструментов и моделей. После установки — тест без инструментов для первых шести ролей.",
                        "Shares tool and model names. Installation includes a tool-free test for the first six roles.",
                      )}
                </p>
                <button
                  className={primary}
                  disabled={!model || !goal.trim()}
                  onClick={() => run(ask)}
                >
                  {t("Отправить модели", "Send to model")}
                </button>
                {change && (
                  <>
                    <div className="grid sm:grid-cols-2 gap-2">
                      {[change.before, change.after].map((v, i) => (
                        <section key={i} className={box}>
                          <strong>
                            {i ? t("После", "After") : t("До", "Before")}
                          </strong>
                          {v.Roles?.map((a) => (
                            <div key={a.ID}>
                              <b>{a.Name}</b>
                              <p>{a.Prompt}</p>
                              <p>{a.Soul}</p>
                            </div>
                          ))}
                        </section>
                      ))}
                    </div>
                    <button className={primary} onClick={() => run(apply)}>
                      {t("Подтвердить изменения", "Confirm edits")}
                    </button>
                  </>
                )}
              </>
            )}
          </section>
        )}
        {mode === "Memory" && (
          <section className={box}>
            <h3>{t("Доступ к общей памяти", "Shared memory access")}</h3>
            {edit?.Roles.map((a) => (
              <div className="flex gap-2 items-center" key={a.ID}>
                <strong className="flex-1">{a.Name}</strong>
                {["grant", "revoke"].map((k) => (
                  <button
                    className={btn}
                    key={k}
                    onClick={() => run(() => record(k, "", a.ID))}
                  >
                    {k === "grant"
                      ? t("Разрешить", "Grant")
                      : t("Отозвать", "Revoke")}
                  </button>
                ))}
              </div>
            ))}
            <textarea
              className={field + " w-full"}
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
            <button
              className={primary}
              disabled={!note.trim()}
              onClick={() => run(() => record("decision", note))}
            >
              {t("Подтвердить решение", "Confirm decision")}
            </button>{" "}
            <button
              className={btn}
              disabled={!note.trim()}
              onClick={() => run(() => record("progress", note))}
            >
              {t("Добавить прогресс", "Add progress")}
            </button>
            {log.map((x) => (
              <article key={x.ID} className={box}>
                <small>
                  {new Date(x.CreatedAt).toLocaleString()} ·{" "}
                  {x.Agent || t("Пользователь", "User")} · {x.Kind}
                </small>
                <p>{x.Text}</p>
                {x.Kind === "proposal" && (
                  <button className={btn} onClick={() => setNote(x.Text)}>
                    {t("На рассмотрение", "Review")}
                  </button>
                )}
              </article>
            ))}
          </section>
        )}
        {p && (
          <section className={box} id="agent-pack-review">
            {exporting && (
              <>
                <button
                  className={btn}
                  onClick={() =>
                    run(() =>
                      preview({
                        Project: project,
                        IncludeMemory: !input.IncludeMemory,
                      }),
                    )
                  }
                >
                  {input.IncludeMemory
                    ? t("Убрать память", "Exclude memory")
                    : t(
                        "Показать для включения до 200 решений и записей прогресса",
                        "Preview up to 200 decisions and progress entries for inclusion",
                      )}
                </button>
                <form
                  className="flex flex-wrap gap-2"
                  onSubmit={(e) => {
                    e.preventDefault();
                    const values = Object.fromEntries(
                      new FormData(e.currentTarget),
                    );
                    void run(() =>
                      preview({
                        Plan: { ...p, ...values },
                        IncludeMemory: input.IncludeMemory,
                      }),
                    );
                  }}
                >
                  {(["Author", "Version", "License", "Category"] as const).map(
                    (k) => (
                      <label key={k}>
                        {k}{" "}
                        <input
                          name={k}
                          className={field + " w-36"}
                          defaultValue={p[k]}
                        />
                      </label>
                    ),
                  )}
                  <button className={btn}>
                    {t("Обновить предпросмотр", "Update preview")}
                  </button>
                </form>
              </>
            )}
            {p.Memory?.length ? (
              <div className={box}>
                <b>
                  {t(
                    "Общая память. Решения импортируются как предложения.",
                    "Shared memory. Decisions import as proposals.",
                  )}
                </b>
                {p.Memory.map((n, i) => (
                  <p key={i}>
                    {n.Kind} · {n.Text}
                  </p>
                ))}
              </div>
            ) : null}
            <h2 className="text-lg font-semibold">
              {p.Name} · {p.Version}
            </h2>
            <div className="break-all">{input.Source}</div>
            <div>
              {p.Author} · {p.Category} · {p.License}
            </div>
            <p>{p.Description}</p>
            <p>{p.Rules}</p>
            {old && (
              <details open>
                <summary>
                  {old.Version} → {p.Version}
                </summary>
                {Array.from(new Set([...Object.keys(old), ...Object.keys(p)]))
                  .filter(
                    (k) =>
                      JSON.stringify(old[k as keyof Plan]) !==
                      JSON.stringify(p[k as keyof Plan]),
                  )
                  .map((k) => (
                    <details key={k}>
                      <summary>{k}</summary>
                      <div className="grid sm:grid-cols-2 gap-2">
                        {[old, p].map((v, i) => (
                          <pre
                            key={i}
                            className="whitespace-pre-wrap break-all"
                          >
                            {JSON.stringify(v[k as keyof Plan], null, 2)}
                          </pre>
                        ))}
                      </div>
                    </details>
                  ))}
              </details>
            )}
            {p.Agents.map((a) => (
              <article className={box} key={a.ID}>
                <strong>
                  {a.Parent && a.Parent + " → "}
                  {a.Name}
                </strong>
                <p>{a.Prompt}</p>
                <p>{a.Soul}</p>
                <p>{a.Skills?.join(", ")}</p>
                {a.Tools?.map((k) => (
                  <div key={k}>
                    {k} ·{" "}
                    {inventory.tools.includes(k)
                      ? t("есть в текущем окружении", "in current environment")
                      : t("требует настройки", "setup required")}
                  </div>
                ))}
                <span>{a.Model}</span>{" "}
                {!exporting && model && (
                  <select
                    className={field}
                    value={mapped[a.ID] || ""}
                    onChange={(e) => map({ ...mapped, [a.ID]: e.target.value })}
                  >
                    <option value="">{model}</option>
                    {models.map((m) => (
                      <option key={m}>{m}</option>
                    ))}
                  </select>
                )}
              </article>
            ))}
            {p.Skills?.map((s) => (
              <details key={s.ID}>
                <summary>Skill · {s.ID}</summary>
                <pre className="whitespace-pre-wrap break-all">
                  {s.Markdown}
                </pre>
              </details>
            ))}
            {p.Workflows?.map((x) => (
              <details key={x.ID}>
                <summary>Workflow · {x.Definition.name}</summary>
                <pre className="whitespace-pre-wrap">
                  {JSON.stringify(x.Definition, null, 2)}
                </pre>
              </details>
            ))}
            <details>
              <summary>manifest.json</summary>
              <pre className="whitespace-pre-wrap break-all">
                {JSON.stringify(p, null, 2)}
              </pre>
            </details>
            <p>
              {exporting
                ? t(
                    "Чаты и личная память исключены. Проверьте все тексты на личные данные перед публикацией.",
                    "Chats and personal memory excluded. Review all text for private data before publishing.",
                  )
                : t(
                    "Проверьте недоверенные инструкции. Доступ к инструментам выдаётся вручную в новом проекте.",
                    "Check untrusted instructions. Grant tools manually in the new project.",
                  )}
            </p>
            {exporting ? (
              <button className={primary} onClick={() => run(download)}>
                {t("Проверил, скачать", "Reviewed, download")} .cavitate
              </button>
            ) : installed ? (
              <>
                <button
                  className={primary}
                  onClick={() => run(() => refresh(installed))}
                >
                  {t("Открыть проект", "Open project")} #{installed}
                </button>
                {model && (
                  <button className={btn} onClick={() => run(simulate)}>
                    {t("Тест без инструментов", "Tool-free test")}
                  </button>
                )}
                <p className="whitespace-pre-wrap">{test}</p>
              </>
            ) : (
              <button className={primary} onClick={() => run(install)}>
                {t("Подтвердить новый проект", "Confirm new project")}
                {!model && t(" без моделей", " without models")}
              </button>
            )}
          </section>
        )}
      </fieldset>
    </div>
  );
}
