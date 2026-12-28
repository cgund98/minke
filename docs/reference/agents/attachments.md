# Attachments

How files get from a person to an agent with a message, and how the chat shows them. The routes are in `openapi/openapi.json`, and [Security](../../concepts/security.md#what-a-person-attaches) says what an attached file can do.

## In the window

Files are attached with the paper clip, by pasting, or by dropping them anywhere on the chat or the new-session screen. They wait under the message box.

- A file is copied as soon as it is attached, one after another. Send waits until all are copied. One that was not has **Try again**, and can be taken out.
- On the new-session screen there is no session to copy to yet. The files stay in the window until the start. Then the new session opens at once, with the message in its box, and sends it when its files are copied. Until then, a file can still be taken out. If one cannot be copied, or the person changes the text, the message waits for them.
- A message can be only files. When sending fails, text and files are back in the box.
- Folders, files over the limit, and more files than a message can have are refused at once.
- Pictures from the clipboard are all called `image.png`, so they become "Pasted image.png", "Pasted image 2.png", and so on. Office apps add a picture of the text that was copied. Then the text is pasted.
- What waits in the box is lost when the window closes.

In the chat, pictures stand above the text and other files are named. More than six pictures end in a tile that shows the rest. `GET` on the attachment's path with `/picture` returns only images, and each is fetched when it is nearly in sight. A picture that is gone says so.

Each one opens in the sidebar: images as [pictures](../projects/files.md#pictures), and text as files of the worktree. `GET` on the attachment's path says what it holds, in the same form as for [those](../projects/files.md#reading-a-file). An attachment never changes, so its window reads it once. It opens without the worktree too.

The desktop window has `dragDropEnabled` off. Otherwise Tauri takes what is dropped, and the page never hears of it.

## From file to agent

| Step | What happens |
| --- | --- |
| Copied | `PUT /api/v1/sessions/{sessionId}/attachments/{attachmentId}` keeps a copy. The client makes the ID, a UUID, so copying again returns the first copy |
| Sent | A message names the IDs. The copies move to where the agent can see them, before the message is [accepted](agent-runner.md#messages) |
| Read | Claude gets the paths, and decides itself what to open |

- Copying works whatever the sandbox does, because the copies are on this computer.
- If one of the IDs is missing, nothing is sent, and the answer is [attachment-not-found](../api/problems.md#attachment-not-found).
- `DELETE` on the same path deletes a copy that was not sent. One that was sent stays, because its message names it.

| Limit | Value |
| --- | --- |
| File | 100 MB |
| Files in a message | 100 |
| Time to copy a file | None. A copy ends when the client goes away, or the API stops |

## Names

A copy keeps the file's name, except for what is unsafe in a path or hard to type for a model:

- `/`, `\`, control characters, and bytes that are not UTF-8 become `-`.
- Every kind of space becomes a normal one. macOS puts a narrow one into the names of screenshots.
- A name has 200 bytes at most, and keeps its extension.

The answer to the copy has the name that was used. In the request it is in the query, because the log leaves queries out.

## Images

A PNG, JPEG, GIF, or WebP of up to 20 MB and 50 million pixels is an `image`, with its width and height. The content decides, not the extension. Everything else is a `file`. Claude gets both in the same way.

Only the beginning is read, so an image can still be broken. A photo that is stored sideways has the size it is stored with.

## Where they are

```text
<app path>/sessions/<session>/uploads/<attachment>/<name>       copied
<app path>/sessions/<session>/attachments/<attachment>/<name>   sent
```

They are outside the worktree, so they never show among its changes. `attachments/` is [mounted](../sandboxes/sandbox.md#containers) read-only in a container, at the same path. On this computer, Claude gets the folder with `--add-dir`. Without that, it would ask before it reads each file.

- A copy is written under another name first, so one that was cut off never looks complete.
- When the API starts, copies that were not sent for 24 hours are deleted.
- Everything goes with the session.

There is no table for them. Which message has which files is in the message itself, and so in Claude's transcript.

## In the message

Claude gets the files after the text, one JSON object on each line:

```text
Why does the legend overlap?

<attached-files>
The user attached these files to this message. Read all of them before you answer.
{"path":"/…/attachments/0f8b6c1e-…/chart.png","kind":"image","width":1440,"height":900}
</attached-files>
```

The sentence is needed. With a picture, a table, and a question about both, Claude Sonnet 5.5 never opened the table without it in 8 tries, and always with it.

A message with a [skill](skills.md) begins with `/name` and a space, and the tags come after the words in the same way. The CLI hands them over inside the skill's arguments.

The chat reads the files back from there. So it can name a file, and leave room for a picture, without looking for either.

## Verification

- `backend/internal/domain/attachment/` has tests for names, limits, IDs, and a session that is deleted during a copy. `backend/internal/domain/picture/` has them for the kinds of images.
- `backend/internal/adapters/folders/attachments_test.go` covers the folders on a real disk, two copies with one ID, and links that lead outside.
- `backend/tests/api/attachments_test.go` covers the real API: a message with files, a file that is too large, a slow one, and a stop during a copy.
- `frontend/src/state/draft.test.ts` covers the copies of a message box, and `frontend/e2e/attachments.spec.ts` attaching and showing files with the real API.
- `backend/tests/api/docker_test.go` covers that a container can read them and cannot change them.
- Not automated: that the real CLI reads them without asking. It was tried with version 2.1.357.
- Not automated: dropping files on the real window. See [the manual checks](../../guides/testing.md#the-tauri-shell).
