import { useEffect, useState } from "react";
import { Button, Form, Table } from "react-bootstrap";
import { ErrorMessage } from "src/components/fragments";
import { getCredentialsSetting, getPlatformURL } from "src/utils/createClient";

interface UsageRow {
  user_id: string;
  username: string;
  user_agent: string;
  requests: number;
  processing_time_ns: number;
}

interface UsageReport {
  windows: string[];
  window: string;
  rows: UsageRow[];
}

const countFormat = new Intl.NumberFormat();
const timeFormat = new Intl.NumberFormat(undefined, {
  maximumFractionDigits: 3,
});

export default function ApiUsage() {
  const [report, setReport] = useState<UsageReport>();
  const [window, setWindow] = useState("");
  const [refresh, setRefresh] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [userFilter, setUserFilter] = useState("");
  const [agentFilter, setAgentFilter] = useState("");
  const [group, setGroup] = useState("both");

  // biome-ignore lint/correctness/useExhaustiveDependencies: Refresh explicitly reloads the current window.
  useEffect(() => {
    const controller = new AbortController();
    const url = new URL("api/admin/usage", getPlatformURL());
    if (window) url.searchParams.set("window", window);
    setLoading(true);
    setError("");
    async function load() {
      try {
        const response = await fetch(url, {
          credentials: getCredentialsSetting(),
          signal: controller.signal,
          headers: import.meta.env.VITE_APIKEY
            ? { ApiKey: import.meta.env.VITE_APIKEY }
            : undefined,
        });
        if (response.status === 404) {
          throw new Error(
            "API usage tracking is disabled. Configure api_usage_windows to enable it.",
          );
        }
        if (!response.ok)
          throw new Error(
            `Could not load API usage (HTTP ${response.status}).`,
          );
        const data: UsageReport = await response.json();
        if (!controller.signal.aborted) setReport(data);
      } catch (err) {
        if (!controller.signal.aborted) {
          setError(
            err instanceof Error ? err.message : "Could not load API usage.",
          );
        }
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    }
    void load();
    return () => controller.abort();
  }, [window, refresh]);

  const userQuery = userFilter.trim().toLowerCase();
  const agentQuery = agentFilter.trim().toLowerCase();
  const grouped = new Map<string, UsageRow>();
  let totalRequests = 0;
  let totalTime = 0;
  for (const row of report?.rows ?? []) {
    if (
      !row.username.toLowerCase().includes(userQuery) &&
      !row.user_id.toLowerCase().includes(userQuery)
    )
      continue;
    if (!row.user_agent.toLowerCase().includes(agentQuery)) continue;
    const key = JSON.stringify([
      group === "agent" ? "" : row.user_id,
      group === "user" ? "" : row.user_agent,
    ]);
    const entry = grouped.get(key);
    if (entry) {
      entry.requests += row.requests;
      entry.processing_time_ns += row.processing_time_ns;
    } else {
      grouped.set(key, { ...row });
    }
    totalRequests += row.requests;
    totalTime += row.processing_time_ns;
  }
  const rows = Array.from(grouped).sort(
    ([keyA, a], [keyB, b]) =>
      b.requests - a.requests || keyA.localeCompare(keyB),
  );
  const seconds = (ns: number) => timeFormat.format(ns / 1e9);

  return (
    <section aria-labelledby="api-usage-title">
      <div className="d-flex justify-content-between align-items-center mb-3">
        <h3 id="api-usage-title" className="mb-0">
          API usage
        </h3>
        <Button
          variant="secondary"
          disabled={loading}
          onClick={() => setRefresh(refresh + 1)}
        >
          Refresh
        </Button>
      </div>
      {error && <ErrorMessage error={error} />}
      {report && (
        <div className="row g-3 mb-3">
          <Form.Group controlId="usage-window" className="col-sm-6 col-lg-3">
            <Form.Label>Window</Form.Label>
            <Form.Select
              value={window || report.window}
              onChange={(event) => setWindow(event.target.value)}
            >
              {report.windows.map((label) => (
                <option key={label}>{label}</option>
              ))}
            </Form.Select>
          </Form.Group>
          <Form.Group controlId="usage-group" className="col-sm-6 col-lg-3">
            <Form.Label>Group by</Form.Label>
            <Form.Select
              value={group}
              onChange={(event) => setGroup(event.target.value)}
            >
              <option value="both">User and user agent</option>
              <option value="user">User</option>
              <option value="agent">User agent</option>
            </Form.Select>
          </Form.Group>
          <Form.Group controlId="usage-user" className="col-sm-6 col-lg-3">
            <Form.Label>Filter by user</Form.Label>
            <Form.Control
              value={userFilter}
              onChange={(event) => setUserFilter(event.target.value)}
            />
          </Form.Group>
          <Form.Group controlId="usage-agent" className="col-sm-6 col-lg-3">
            <Form.Label>Filter by user agent</Form.Label>
            <Form.Control
              value={agentFilter}
              onChange={(event) => setAgentFilter(event.target.value)}
            />
          </Form.Group>
        </div>
      )}
      {loading && <p role="status">Loading API usage…</p>}
      {report &&
        !loading &&
        !error &&
        (rows.length === 0 ? (
          <p>No API requests match this window and filters.</p>
        ) : (
          <>
            <p>
              {countFormat.format(totalRequests)} requests ·{" "}
              {seconds(totalTime)} s total processing time
            </p>
            <Table responsive striped>
              <thead>
                <tr>
                  {group !== "agent" && <th scope="col">User</th>}
                  {group !== "user" && <th scope="col">User agent</th>}
                  <th scope="col" className="text-end">
                    Requests
                  </th>
                  <th scope="col" className="text-end">
                    Processing time (s)
                  </th>
                </tr>
              </thead>
              <tbody>
                {rows.map(([key, row]) => (
                  <tr key={key}>
                    {group !== "agent" && (
                      <td title={row.user_id}>{row.username || row.user_id}</td>
                    )}
                    {group !== "user" && (
                      <td className="text-break">{row.user_agent}</td>
                    )}
                    <td className="text-end">
                      {countFormat.format(row.requests)}
                    </td>
                    <td className="text-end">
                      {seconds(row.processing_time_ns)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </>
        ))}
    </section>
  );
}
