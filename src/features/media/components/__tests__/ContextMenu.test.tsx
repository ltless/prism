import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ContextMenu, type ContextMenuItem } from "../ContextMenu";

vi.mock("motion/react", () => {
  const MotionTag = ({ children, ...props }: Record<string, unknown>) => {
    const { initial: _initial, animate: _animate, transition: _transition, exit: _exit, ...rest } = props;
    return <div {...(rest as Record<string, never>) }>{children as ReactNode}</div>;
  };
  return {
    m: new Proxy({}, { get: () => MotionTag }),
    AnimatePresence: ({ children }: { children: ReactNode }) => <>{children}</>,
  };
});

function makeItems(): ContextMenuItem[] {
  return [
    { label: "Rename", onClick: vi.fn() },
    {
      label: "Move to Folder",
      onClick: vi.fn(),
      subItems: [
        { label: "Folder A", onClick: vi.fn() },
        { label: "Folder B", onClick: vi.fn() },
      ],
    },
    { label: "Delete", onClick: vi.fn() },
  ];
}

function openMenu() {
  render(
    <ContextMenu items={makeItems()}>
      <button type="button">Card</button>
    </ContextMenu>,
  );
  const card = screen.getByRole("button", { name: "Card" });
  card.focus();
  fireEvent.keyDown(card, { key: "F10", shiftKey: true });
  return screen.getByRole("menu", { name: "Context menu" });
}

describe("ContextMenu keyboard navigation", () => {
  it("navigates the main menu, enters the submenu, and returns to the parent", async () => {
    openMenu();

    const rename = screen.getByRole("menuitem", { name: "Rename" });
    expect(document.activeElement).toBe(rename);

    fireEvent.keyDown(rename, { key: "ArrowDown" });
    const move = screen.getByRole("menuitem", { name: "Move to Folder" });
    expect(document.activeElement).toBe(move);

    fireEvent.keyDown(move, { key: "ArrowRight" });
    const folderA = await screen.findByRole("menuitem", { name: "Folder A" });
    await waitFor(() => expect(document.activeElement).toBe(folderA));

    const folderB = screen.getByRole("menuitem", { name: "Folder B" });
    fireEvent.keyDown(folderA, { key: "ArrowDown" });
    expect(document.activeElement).toBe(folderB);
    fireEvent.keyDown(folderB, { key: "ArrowUp" });
    expect(document.activeElement).toBe(folderA);

    fireEvent.keyDown(folderA, { key: "ArrowLeft" });
    expect(screen.queryByRole("menu", { name: "Move to Folder" })).toBeNull();
    await waitFor(() => expect(document.activeElement).toBe(move));

    fireEvent.keyDown(move, { key: "ArrowDown" });
    expect(document.activeElement).toBe(screen.getByRole("menuitem", { name: "Delete" }));
  });
});
