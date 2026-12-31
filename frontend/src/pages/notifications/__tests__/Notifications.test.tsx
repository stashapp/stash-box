import { screen } from "@testing-library/react";
import { renderForm } from "src/test/renderForm";
import { beforeEach, describe, expect, it, vi } from "vitest";
import Notifications from "../Notifications";

const { query } = vi.hoisted(() => ({ query: vi.fn() }));
vi.mock("src/graphql/queries", async (importOriginal) => ({
  ...(await importOriginal<typeof import("src/graphql/queries")>()),
  useConfig: () => ({}),
  useUnreadNotificationsCount: () => ({}),
  useNotifications: query,
}));

const visit = (search = "", id = "alice") =>
  renderForm(<Notifications />, {
    route: `/notifications${search}`,
    auth: { authenticated: true, user: { id, name: id } },
  });

const toggle = () => screen.getByLabelText("Unread Only");

describe("Unread Only", () => {
  beforeEach(() => {
    localStorage.clear();
    query.mockReturnValue({
      loading: false,
      data: { queryNotifications: { count: 0, notifications: [] } },
    });
  });

  it("remembers both settings when returning to the notifications page", async () => {
    const first = visit("?page=3");
    expect(toggle()).not.toBeChecked();
    await first.user.click(toggle());
    expect(query.mock.lastCall?.[0].input).toMatchObject({
      page: 1,
      unread_only: true,
    });
    first.unmount();

    const second = visit();
    expect(toggle()).toBeChecked();
    expect(query.mock.lastCall?.[0].input.unread_only).toBe(true);
    await second.user.click(toggle());
    second.unmount();

    visit();
    expect(toggle()).not.toBeChecked();
    expect(query.mock.lastCall?.[0].input.unread_only).toBe(false);
  });

  it("honors an explicit URL filter without changing the saved preference", async () => {
    const first = visit();
    await first.user.click(toggle());
    first.unmount();

    const linked = visit("?unread=false");
    expect(toggle()).not.toBeChecked();
    expect(query.mock.lastCall?.[0].input.unread_only).toBe(false);
    linked.unmount();

    visit();
    expect(toggle()).toBeChecked();
  });

  it("keeps the preference separate for each user", async () => {
    const first = visit();
    await first.user.click(toggle());
    first.unmount();

    visit("", "bob");
    expect(toggle()).not.toBeChecked();
  });

  it("still filters via the URL if storage is unavailable", async () => {
    const unavailable = () => {
      throw new Error("Storage unavailable");
    };
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(unavailable);
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(unavailable);
    try {
      const { user } = visit();
      await user.click(toggle());
      expect(toggle()).toBeChecked();
      expect(query.mock.lastCall?.[0].input.unread_only).toBe(true);
    } finally {
      vi.restoreAllMocks();
    }
  });
});
