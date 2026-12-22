import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useApiUsage } from "src/graphql";
import { ApiUsageGroup } from "src/graphql/types";
import { expect, it, vi } from "vitest";
import ApiUsage from "../ApiUsage";

vi.mock(import("src/graphql"), async (importOriginal) => ({
  ...(await importOriginal()),
  useApiUsage: vi.fn(),
}));

it("queries the selected window, group, and filters and displays the report", async () => {
  vi.mocked(useApiUsage).mockReturnValue({
    data: {
      queryApiUsage: {
        enabled: true,
        windows: ["1h", "24h"],
        window: "1h",
        page: 1,
        count: 1,
        requests: 5,
        processing_time_seconds: 3,
        rows: [
          {
            user_id: "1",
            username: "alice",
            user_agent: "Client",
            requests: 5,
            processing_time_seconds: 3,
          },
        ],
      },
    },
    loading: false,
  } as ReturnType<typeof useApiUsage>);
  render(<ApiUsage />);
  expect(await screen.findByText("alice")).toBeInTheDocument();
  expect(
    screen.getByText("5 requests · 3 s total processing time"),
  ).toBeInTheDocument();

  fireEvent.change(screen.getByLabelText("Window"), {
    target: { value: "24h" },
  });
  fireEvent.change(screen.getByLabelText("Group by"), {
    target: { value: ApiUsageGroup.USER_AGENT },
  });
  fireEvent.change(screen.getByLabelText("Filter by user"), {
    target: { value: "ali" },
  });
  fireEvent.change(screen.getByLabelText("Filter by user agent"), {
    target: { value: "client" },
  });
  await waitFor(() =>
    expect(useApiUsage).toHaveBeenLastCalledWith({
      input: {
        window: "24h",
        group: ApiUsageGroup.USER_AGENT,
        user: "ali",
        user_agent: "client",
        page: 1,
        per_page: 25,
      },
    }),
  );
  expect(screen.getByText("Client")).toBeInTheDocument();
  expect(screen.queryByText("alice")).toBeNull();
});
