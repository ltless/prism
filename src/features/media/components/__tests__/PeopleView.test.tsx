import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, waitFor, within } from "@testing-library/react";
import { PeopleView } from "../PeopleView";
import type { Folder, MediaItem, PersonDetail, PersonSummary } from "../../types";
import {
  deletePersonAction,
  fetchMergeCandidatesAction,
  fetchPeoplePageAction,
  mergePeopleAction,
  movePersonMediaAction,
  reclusterPeopleAction,
  removePersonMediaAction,
  renamePersonAction,
  splitPersonMediaAction,
} from "../../services/peopleActions";

const { routerPush, routerRefresh } = vi.hoisted(() => ({
  routerPush: vi.fn(),
  routerRefresh: vi.fn(),
}));

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: routerPush, refresh: routerRefresh }),
}));

vi.mock("next/image", () => ({
  default: ({ src, alt }: { src: string; alt: string }) => (
    // eslint-disable-next-line @next/next/no-img-element
    <img src={src} alt={alt} />
  ),
}));

const MotionTag = ({ children, ...props }: Record<string, unknown>) => {
  const { initial: _initial, animate: _animate, transition: _transition, exit: _exit, ...rest } = props;
  return <div {...(rest as Record<string, never>)}>{children as ReactNode}</div>;
};

vi.mock("motion/react", () => ({
  m: new Proxy({}, { get: () => MotionTag }),
  motion: new Proxy({}, { get: () => MotionTag }),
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
      <button type="button" onClick={onClose}>
        Close mock
      </button>
    </div>
  ),
}));

vi.mock("../../services/peopleActions", () => ({
  renamePersonAction: vi.fn(),
  mergePeopleAction: vi.fn(),
  movePersonMediaAction: vi.fn(),
  fetchMergeCandidatesAction: vi.fn(),
  fetchPeoplePageAction: vi.fn(),
  splitPersonMediaAction: vi.fn(),
  removePersonMediaAction: vi.fn(),
  reclusterPeopleAction: vi.fn(),
  deletePersonAction: vi.fn(),
}));

const folders: Folder[] = [{ id: "f1", name: "Holidays" }];

const alice: PersonSummary = {
  id: "p1",
  name: "Alice",
  faceCount: 2,
  photoCount: 2,
  coverFaceId: "face-a1",
};

const bob: PersonSummary = {
  id: "p2",
  name: "",
  faceCount: 1,
  photoCount: 1,
  coverFaceId: null,
};

function makeItem(id: string, title: string): MediaItem {
  return {
    id,
    title,
    filePath: `${id}.jpg`,
    mimeType: "image/jpeg",
    size: 1024,
    width: 1600,
    height: 1200,
    hash: id,
  };
}

const detail: PersonDetail = {
  ...alice,
  items: [makeItem("m1", "Beach day"), makeItem("m2", "Mountain hike")],
  total: 2,
};

describe("PeopleView", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(renamePersonAction).mockResolvedValue({ success: true });
    vi.mocked(mergePeopleAction).mockResolvedValue({ success: true, targetId: "p2" });
    vi.mocked(fetchMergeCandidatesAction).mockResolvedValue({
      success: true,
      items: [{ ...bob, similarity: 0.82, clusterMatch: true }],
    });
    vi.mocked(movePersonMediaAction).mockResolvedValue({
      success: true,
      sourceDeleted: false,
      targetId: "p2",
    });
    vi.mocked(splitPersonMediaAction).mockResolvedValue({
      success: true,
      personId: "p-new",
      sourceDeleted: false,
    });
    vi.mocked(removePersonMediaAction).mockResolvedValue({ success: true, sourceDeleted: false });
    vi.mocked(reclusterPeopleAction).mockResolvedValue({ success: true });
    vi.mocked(deletePersonAction).mockResolvedValue({ success: true });
  });

  it("shows an empty state when no people have been clustered yet", () => {
    const { getByText, getByRole } = render(
      <PeopleView people={[]} detail={null} folders={folders} />,
    );
    expect(getByRole("heading", { name: "People" })).toBeTruthy();
    expect(getByText("No people yet")).toBeTruthy();
  });

  it("renders people cards with face crops, counts, and detail links", () => {
    const { getByText, getByAltText, getByRole } = render(
      <PeopleView people={[alice, bob]} detail={null} folders={folders} />,
    );

    expect(getByText("2 people")).toBeTruthy();
    const aliceLink = getByRole("link", { name: /Alice/ });
    expect(aliceLink.getAttribute("href")).toBe("/dashboard/people?person=p1");
    const avatar = getByAltText("Alice");
    expect(avatar.getAttribute("src")).toBe("/api/v1/people/faces/face-a1/crop");
    expect(getByText(/2 photos/)).toBeTruthy();
    expect(getByText("Unnamed person")).toBeTruthy();
    expect(getByRole("link", { name: /Unnamed person/ }).getAttribute("href")).toBe(
      "/dashboard/people?person=p2",
    );
  });

  it("shows a not-found state for a missing or locked person", () => {
    const { getByText, getByRole } = render(
      <PeopleView people={[alice]} detail={null} personNotFound folders={folders} />,
    );
    expect(getByText("Person not found")).toBeTruthy();
    expect(getByRole("link", { name: /Back to people/ }).getAttribute("href")).toBe(
      "/dashboard/people",
    );
  });

  it("renders person detail, opens the lightbox, and navigates between photos", () => {
    const { getByRole, getByText, queryByRole } = render(
      <PeopleView people={[alice, bob]} detail={detail} folders={folders} />,
    );

    expect(getByRole("heading", { name: "Alice" })).toBeTruthy();
    expect(getByText(/2 photos/)).toBeTruthy();
    expect(getByRole("link", { name: /All people/ }).getAttribute("href")).toBe(
      "/dashboard/people",
    );

    fireEvent.click(getByRole("button", { name: "Open Beach day" }));
    const dialog = getByRole("dialog", { name: "Lightbox mock" });
    expect(dialog.textContent).toContain("Beach day");
    expect(dialog.textContent).toContain("0/2");

    fireEvent.click(within(dialog).getByRole("button", { name: "Close mock" }));
    expect(queryByRole("dialog", { name: "Lightbox mock" })).toBeNull();

    fireEvent.click(getByRole("button", { name: "Open Mountain hike" }));
    expect(getByRole("dialog", { name: "Lightbox mock" }).textContent).toContain("1/2");
  });

  it("renames a person and reflects the new name", async () => {
    const { getByRole, queryByRole } = render(
      <PeopleView people={[alice, bob]} detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Rename" }));
    const dialog = getByRole("dialog", { name: "Rename person" });
    const input = within(dialog).getByLabelText("Person name");
    fireEvent.change(input, { target: { value: "  Alicia  " } });
    fireEvent.click(within(dialog).getByRole("button", { name: /Save/ }));

    await waitFor(() => {
      expect(renamePersonAction).toHaveBeenCalledWith("p1", "Alicia");
    });
    await waitFor(() => {
      expect(queryByRole("dialog", { name: "Rename person" })).toBeNull();
    });
    expect(getByRole("heading", { name: "Alicia" })).toBeTruthy();
  });

  it("shows an error when renaming fails", async () => {
    vi.mocked(renamePersonAction).mockResolvedValue({ success: false, error: "Name is invalid" });
    const { getByRole } = render(
      <PeopleView people={[alice, bob]} detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Rename" }));
    const dialog = getByRole("dialog", { name: "Rename person" });
    fireEvent.change(within(dialog).getByLabelText("Person name"), { target: { value: "Alicia" } });
    fireEvent.click(within(dialog).getByRole("button", { name: /Save/ }));

    await waitFor(() => {
      expect(within(dialog).getByRole("alert").textContent).toContain("Name is invalid");
    });
  });

  it("merges the current person into a selected candidate", async () => {
    const { getByRole } = render(
      <PeopleView people={[alice, bob]} detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Merge" }));
    const dialog = getByRole("dialog", { name: "Merge person" });
    const confirm = within(dialog).getByRole("button", { name: "Merge" });
    expect((confirm as HTMLButtonElement).disabled).toBe(true);

    // Current person is excluded from candidates.
    expect(within(dialog).queryByRole("radio", { name: /Alice/ })).toBeNull();
    fireEvent.click(within(dialog).getByRole("radio", { name: /Unnamed person/ }));
    expect((confirm as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(confirm);

    await waitFor(() => {
      expect(mergePeopleAction).toHaveBeenCalledWith("p1", "p2");
    });
    await waitFor(() => {
      expect(routerPush).toHaveBeenCalledWith("/dashboard/people?person=p2");
      expect(routerRefresh).toHaveBeenCalled();
    });
  });

  it("ranks merge candidates by similarity when the merge dialog opens", async () => {
    const carol: PersonSummary = { id: "p3", name: "Carol", faceCount: 1, photoCount: 1, coverFaceId: null };
    vi.mocked(fetchMergeCandidatesAction).mockResolvedValue({
      success: true,
      items: [
        { ...bob, similarity: 0.2, clusterMatch: false },
        { ...alice, similarity: 1 },
        { ...carol, similarity: 0.78, clusterMatch: true },
      ],
    });
    const { getByRole, findByText } = render(
      <PeopleView people={[alice, bob, carol]} detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Merge" }));
    expect(await findByText(/78% · likely match/)).toBeTruthy();
    expect(await findByText(/20% similar/)).toBeTruthy();
    const dialog = getByRole("dialog", { name: "Merge person" });
    const radios = within(dialog).getAllByRole("radio");
    // Carol is most similar, Bob least; current person is excluded.
    await waitFor(() => {
      expect(radios[0].getAttribute("value")).toBe("p3");
    });
    expect(radios[radios.length - 1].getAttribute("value")).toBe("p2");
  });

  it("includes ranked merge candidates beyond the loaded people page", async () => {
    const carol: PersonSummary = { id: "p3", name: "Carol", faceCount: 1, photoCount: 1, coverFaceId: null };
    vi.mocked(fetchMergeCandidatesAction).mockResolvedValue({
      success: true,
      items: [
        { ...carol, similarity: 0.9, clusterMatch: true },
        { ...alice, similarity: 1 },
      ],
    });
    const { getByRole } = render(
      <PeopleView people={[alice, bob]} peopleTotal={2} detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Merge" }));
    const dialog = getByRole("dialog", { name: "Merge person" });
    await waitFor(() => {
      const radios = within(dialog).getAllByRole("radio");
      expect(radios.map((r) => r.getAttribute("value"))).toEqual(["p3", "p2"]);
    });
  });

  it("loads more people from the move dialog when the list is paged", async () => {
    vi.mocked(fetchPeoplePageAction).mockResolvedValue({
      success: true,
      items: [bob],
      total: 2,
      hasMore: false,
    });
    const { getByRole, findByRole } = render(
      <PeopleView people={[alice]} peopleTotal={2} peopleHasMore detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Move Beach day to another person" }));
    const dialog = getByRole("dialog", { name: "Move photo to another person" });
    expect(within(dialog).queryByRole("radio")).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: /Load more people/ }));
    await waitFor(() => {
      expect(fetchPeoplePageAction).toHaveBeenCalledWith(2);
    });
    expect((await findByRole("radio", { name: /Unnamed person/ })).getAttribute("value")).toBe("p2");
  });

  it("moves a photo to another person", async () => {
    const { getByRole } = render(
      <PeopleView people={[alice, bob]} detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Move Beach day to another person" }));
    const dialog = getByRole("dialog", { name: "Move photo to another person" });
    fireEvent.click(within(dialog).getByRole("radio", { name: /Unnamed person/ }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Move" }));

    await waitFor(() => {
      expect(movePersonMediaAction).toHaveBeenCalledWith("p1", "m1", "p2");
    });
    await waitFor(() => {
      expect(routerPush).toHaveBeenCalledWith("/dashboard/people?person=p2");
      expect(routerRefresh).toHaveBeenCalled();
    });
  });

  it("reclusters people from the list header after confirmation", async () => {
    const { getByRole } = render(
      <PeopleView people={[alice, bob]} detail={null} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Recluster" }));
    const dialog = getByRole("dialog", { name: "Recluster people?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Recluster" }));

    await waitFor(() => {
      expect(reclusterPeopleAction).toHaveBeenCalledTimes(1);
    });
    await waitFor(() => {
      expect(routerRefresh).toHaveBeenCalled();
    });
  });

  it("splits a photo's faces into a new person", async () => {
    const { getByRole } = render(
      <PeopleView people={[alice, bob]} detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Split Beach day from Alice" }));
    const dialog = getByRole("dialog", { name: "Split into a new person?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Split" }));

    await waitFor(() => {
      expect(splitPersonMediaAction).toHaveBeenCalledWith("p1", "m1");
    });
    await waitFor(() => {
      expect(routerPush).toHaveBeenCalledWith("/dashboard/people?person=p-new");
      expect(routerRefresh).toHaveBeenCalled();
    });
  });

  it("removes a photo from a person", async () => {
    const { getByRole } = render(
      <PeopleView people={[alice, bob]} detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Remove Beach day from Alice" }));
    const dialog = getByRole("dialog", { name: "Remove from person?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove" }));

    await waitFor(() => {
      expect(removePersonMediaAction).toHaveBeenCalledWith("p1", "m1");
    });
    await waitFor(() => {
      expect(routerRefresh).toHaveBeenCalled();
    });
  });

  it("deletes a person after confirmation", async () => {
    const { getByRole } = render(
      <PeopleView people={[alice, bob]} detail={detail} folders={folders} />,
    );

    fireEvent.click(getByRole("button", { name: "Delete" }));
    const dialog = getByRole("dialog", { name: "Delete person?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Delete person" }));

    await waitFor(() => {
      expect(deletePersonAction).toHaveBeenCalledWith("p1");
    });
    await waitFor(() => {
      expect(routerPush).toHaveBeenCalledWith("/dashboard/people");
      expect(routerRefresh).toHaveBeenCalled();
    });
  });
});
