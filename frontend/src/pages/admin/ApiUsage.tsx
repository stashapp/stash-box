import { useState } from "react";
import { Button, Form, Table } from "react-bootstrap";
import { ErrorMessage } from "src/components/fragments";
import { List } from "src/components/list";
import { useApiUsage } from "src/graphql";
import { ApiUsageGroup, type ApiUsageQueryInput } from "src/graphql/types";
import { useDebouncedCallback } from "src/hooks";

const PER_PAGE = 25;
const counts = new Intl.NumberFormat();
const seconds = new Intl.NumberFormat(undefined, { maximumFractionDigits: 3 });

const groups = [
  { value: ApiUsageGroup.USER_AND_USER_AGENT, label: "User and user agent" },
  { value: ApiUsageGroup.USER, label: "User" },
  { value: ApiUsageGroup.USER_AGENT, label: "User agent" },
];

export default function ApiUsage() {
  const [input, setInput] = useState<ApiUsageQueryInput>({
    group: ApiUsageGroup.USER_AND_USER_AGENT,
    page: 1,
    per_page: PER_PAGE,
  });
  const { data, previousData, loading, error, refetch } = useApiUsage({
    input,
  });
  const report = data?.queryApiUsage;
  const displayed = report ?? previousData?.queryApiUsage;
  const updateFilters = (filters: Partial<ApiUsageQueryInput>) =>
    setInput((current) => ({ ...current, ...filters, page: 1 }));
  const filterUser = useDebouncedCallback(
    (user: string) => updateFilters({ user }),
    250,
  );
  const filterAgent = useDebouncedCallback(
    (user_agent: string) => updateFilters({ user_agent }),
    250,
  );
  const showUser = input.group !== ApiUsageGroup.USER_AGENT;
  const showAgent = input.group !== ApiUsageGroup.USER;

  return (
    <section aria-labelledby="api-usage-title">
      <div className="d-flex justify-content-between align-items-center mb-3">
        <h3 id="api-usage-title" className="mb-0">
          API usage
        </h3>
        <Button
          variant="secondary"
          disabled={loading}
          onClick={() => {
            void refetch().catch(() => undefined);
          }}
        >
          Refresh
        </Button>
      </div>

      {error && <ErrorMessage error={error.message} />}
      {report?.enabled === false && (
        <p>
          API usage tracking is disabled. Configure{" "}
          <code>api_usage_windows</code> to enable it.
        </p>
      )}
      {displayed?.enabled && (
        <div className="row g-3 mb-3">
          <Form.Group controlId="usage-window" className="col-sm-6 col-lg-3">
            <Form.Label>Window</Form.Label>
            <Form.Select
              value={input.window ?? displayed.window ?? ""}
              onChange={(event) =>
                updateFilters({ window: event.target.value })
              }
            >
              {displayed.windows.map((window) => (
                <option key={window}>{window}</option>
              ))}
            </Form.Select>
          </Form.Group>
          <Form.Group controlId="usage-group" className="col-sm-6 col-lg-3">
            <Form.Label>Group by</Form.Label>
            <Form.Select
              value={input.group}
              onChange={(event) => {
                const group = groups.find(
                  ({ value }) => value === event.target.value,
                );
                if (group) updateFilters({ group: group.value });
              }}
            >
              {groups.map(({ value, label }) => (
                <option key={value} value={value}>
                  {label}
                </option>
              ))}
            </Form.Select>
          </Form.Group>
          <Form.Group controlId="usage-user" className="col-sm-6 col-lg-3">
            <Form.Label>Filter by user</Form.Label>
            <Form.Control
              onChange={(event) => filterUser(event.target.value)}
            />
          </Form.Group>
          <Form.Group controlId="usage-agent" className="col-sm-6 col-lg-3">
            <Form.Label>Filter by user agent</Form.Label>
            <Form.Control
              onChange={(event) => filterAgent(event.target.value)}
            />
          </Form.Group>
        </div>
      )}

      {!error && (loading || report?.enabled) && (
        <List
          page={report?.page ?? input.page ?? 1}
          setPage={(page) => setInput((current) => ({ ...current, page }))}
          perPage={PER_PAGE}
          loading={loading}
          listCount={report?.count}
          entityName="API usage"
        >
          {report && (
            <>
              <p>
                {counts.format(report.requests)} requests ·{" "}
                {seconds.format(report.processing_time_seconds)} s total
                processing time
              </p>
              <Table responsive striped>
                <thead>
                  <tr>
                    {showUser && <th scope="col">User</th>}
                    {showAgent && <th scope="col">User agent</th>}
                    <th scope="col" className="text-end">
                      Requests
                    </th>
                    <th scope="col" className="text-end">
                      Processing time (s)
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {report.rows.map((row) => (
                    <tr key={JSON.stringify([row.user_id, row.user_agent])}>
                      {showUser && (
                        <td title={row.user_id}>
                          {row.username || row.user_id}
                        </td>
                      )}
                      {showAgent && (
                        <td className="text-break">{row.user_agent}</td>
                      )}
                      <td className="text-end">
                        {counts.format(row.requests)}
                      </td>
                      <td className="text-end">
                        {seconds.format(row.processing_time_seconds)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            </>
          )}
        </List>
      )}
    </section>
  );
}
