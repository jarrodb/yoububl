import { useEffect, useId, useState } from "react";
import { fetchMembers, removeMember } from "../../api/boards";
import type { Member } from "../../api/boards";
import { Confirm } from "./Confirm";
import { formatDate } from "./format";

interface MembersProps {
  boardId: string;
  boardName: string;
  /** The owner can remove members. */
  owner: boolean;
  /** Called after a removal so the page can refresh its count. */
  onRemoved: () => void;
}

/** Who is in the board, owner first. The owner can remove a member. */
export function Members({
  boardId,
  boardName,
  owner,
  onRemoved,
}: MembersProps) {
  const [members, setMembers] = useState<Member[] | null>(null);
  const [failed, setFailed] = useState(false);
  const title = useId();

  useEffect(() => {
    const abort = new AbortController();
    void fetchMembers(boardId, abort.signal).then((out) => {
      if (abort.signal.aborted) return;
      if (out.ok) setMembers(out.data.items ?? []);
      else setFailed(true);
    });
    return () => {
      abort.abort();
    };
  }, [boardId]);

  return (
    <section className="board-section" aria-labelledby={title}>
      <h2 id={title}>Members</h2>
      {failed && (
        <p className="form-error">
          The members did not load. Reload to try again.
        </p>
      )}
      {members === null && !failed && (
        <p className="status" role="status">
          Loading…
        </p>
      )}
      {members !== null && (
        <ul className="plain-list" aria-label="Members">
          {members.map((m) => {
            const handle = m.handle;
            return (
              <li key={handle ?? `${m.role}-${m.joined_at}`}>
                <span>
                  <strong>{handle ? `@${handle}` : "A member"}</strong>
                  <span className="board-meta">
                    {" "}
                    {m.role === "owner"
                      ? "Owner"
                      : `Joined ${formatDate(m.joined_at)}`}
                  </span>
                </span>
                {owner && m.role !== "owner" && handle !== null && (
                  <Confirm
                    label="Remove"
                    ariaLabel={`Remove @${handle}`}
                    question={
                      <>
                        Remove @{handle} from {boardName}? They lose access at
                        once. Their memes stay in the board.
                      </>
                    }
                    confirmLabel="Remove member"
                    busyLabel="Removing"
                    run={() => removeMember(boardId, handle)}
                    onDone={() => {
                      setMembers((cur) =>
                        (cur ?? []).filter((x) => x.handle !== handle),
                      );
                      onRemoved();
                    }}
                  />
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
