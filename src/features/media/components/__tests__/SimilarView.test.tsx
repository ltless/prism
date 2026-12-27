import type { ReactNode } from "react";
import { describe, it, expect, vi } from "vitest";
import { render, fireEvent } from "@testing-library/react";
import { SimilarView } from "../SimilarView";
import type { Folder, MediaItem } from "../../types";

vi.mock("next/image", () => ({
  default: ({ src, alt }: { src: string; alt: string }) => (
    // eslint-disable-next-line @next/next/no-img-element
    <img src={src} alt={alt} />
  ),
}));

vi.mock("motion/react", () => ({
  AnimatePresence: ({ children }: { children: ReactNode }) => <>{children}</>,
}));

vi.mock("../Lightbox", () => ({
  Lightbox: ({
    item,
    currentIndex,
    totalItems,
    onClose,
  }: {
    item: MediaItem;
    currentIndex?: number;
    totalItems?: number;
    onClose: () => void;
  }) => (
    <div role="dialog" aria-label="Lightbox mock">
      <span>{item.title}</span>
      <span>{`${currentIndex}/${totalItems}`}</span>
      <button type="button" onClick={onClose}>Close mock</button>
    </div>
  ),
}));

const folders: Folder[] = [
  { id: "f1", name: "Holidays" },
  { id: "f2", name: "Pets" },
];

function makeItem(overrides: Partial<MediaItem>): MediaItem {
  return {
    id: "media-1",
    title: "Beach",
    filePath: "beach.jpg",
    mimeType: "image/jpeg",
    size: 1024,
    width: 1600,
    height: 1200,
    hash: "hash",
    ...overrides,
  };
}

const source = makeItem({ id: "src", title: "Sunset at sea", filePath: "sunset.jpg", folderId: "f1" });
const items = [
  makeItem({ id: "a", title: "Beach dusk", filePath: "a.jpg", folderId: "f1", similarity: 0.92 }),
  makeItem({ id: "b", title: "Dogs on beach", filePath: "b.jpg", folderId: "f2", similarity: 0.746 }),
];

describe("SimilarView", () => {
  it("prompts to pick a photo or video when no source id is given", () => {
    const { getByText, getByRole } = render(<SimilarView source={null} items={[]} folders={folders} />);
    expect(getByText("Choose a photo or video to start")).toBeTruthy();
    const back = getByRole("link", { name: /Back to library/i });
    expect(back.getAttribute("href")).toBe("/dashboard");
  });

  it("explains when the source item cannot be loaded", () => {
    const { getByText } = render(<SimilarView source={null} items={[]} folders={folders} notFound />);
    expect(getByText("Photo or video not found")).toBeTruthy();
  });

  it("renders source details and ranked similar items with scores and folders", () => {
    const { getByText, getByAltText, getAllByText } = render(
      <SimilarView source={source} items={items} folders={folders} />,
    );

    expect(getByText("Sunset at sea")).toBeTruthy();
    expect(getByText("2 related")).toBeTruthy();

    expect(getByText("Beach dusk")).toBeTruthy();
    expect(getByText("Dogs on beach")).toBeTruthy();
    expect(getByText("92%")).toBeTruthy();
    expect(getByText("75%")).toBeTruthy();
    // Folder name appears on the source card and the first similar item.
    expect(getAllByText("Holidays")).toHaveLength(2);
    expect(getByText("Pets")).toBeTruthy();
    // Source image plus one thumbnail per similar item.
    expect(getByAltText("Sunset at sea").getAttribute("src")).toContain("/api/v1/media/files/sunset.jpg?thumb=1");
  });

  it("shows an empty state when the source has no similar photos or videos yet", () => {
    const { getByText } = render(<SimilarView source={source} items={[]} folders={folders} />);
    expect(getByText("No similar photos or videos yet")).toBeTruthy();
  });

  it("opens the lightbox on a similar item and closes it", () => {
    const { getByRole, queryByRole } = render(
      <SimilarView source={source} items={items} folders={folders} />,
    );
    expect(queryByRole("dialog")).toBeNull();

    fireEvent.click(getByRole("button", { name: "Open Beach dusk, 92% similar" }));
    const dialog = getByRole("dialog", { name: "Lightbox mock" });
    expect(dialog.textContent).toContain("Beach dusk");
    expect(dialog.textContent).toContain("0/2");

    fireEvent.click(getByRole("button", { name: "Close mock" }));
    expect(queryByRole("dialog")).toBeNull();

    fireEvent.click(getByRole("button", { name: "Open Dogs on beach, 75% similar" }));
    expect(getByRole("dialog", { name: "Lightbox mock" }).textContent).toContain("1/2");
  });
});
