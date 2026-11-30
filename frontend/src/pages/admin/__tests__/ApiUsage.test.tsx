import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import ApiUsage from "../ApiUsage";

it("groups matching requests and processing time by user agent", async () => {
  const fetch = vi.fn().mockResolvedValue({
    ok: true,
    json: async () => ({
      windows: ["1h"],
      window: "1h",
      rows: [
        {
          user_id: "1",
          username: "alice",
          user_agent: "Client",
          requests: 2,
          processing_time_ns: 1e9,
        },
        {
          user_id: "2",
          username: "bob",
          user_agent: "Client",
          requests: 3,
          processing_time_ns: 2e9,
        },
      ],
    }),
  });
  vi.stubGlobal("fetch", fetch);
  try {
    render(<ApiUsage />);
    expect(await screen.findByText("alice")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Group by"), {
      target: { value: "agent" },
    });
    expect(screen.getAllByText("Client")).toHaveLength(1);
    expect(
      screen.getByText("5 requests · 3 s total processing time"),
    ).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Filter by user"), {
      target: { value: "ali" },
    });
    expect(
      screen.getByText("2 requests · 1 s total processing time"),
    ).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Filter by user agent"), {
      target: { value: "other" },
    });
    expect(screen.getByText(/No API requests match/)).toBeInTheDocument();
  } finally {
    vi.unstubAllGlobals();
  }
});
