# ADR 0005: Operation output is a bounded preview with on-demand detail

## Status

Accepted (2026-12-04)

## Context

The status document is a full snapshot sent over SSE. It contains the newest Git operations
(up to 50) with their captured output. Hook failures can produce large output, so the amount of
output stored per operation directly affects every status frame and every client that reconnects.

The UI needs two different things: a short, stable excerpt inline, and the complete captured output
when the user asks for it. Raising the status output limit to make the inline view complete would
inflate every status frame for information that is almost never read. Keeping the status preview
small and serving the full output on demand keeps the stream bounded without losing the detail.

## Rules & Solutions

- **Status preview ->** `operations[].output` in the status document and the SSE stream is a bounded
  preview, controlled by `git.outputPreviewLimit` (default 16 KiB). Never raise this limit to make a
  detail view complete.
- **Full output ->** The operation manager stores the full captured output separately, bounded by
  `git.outputLimit` (default 256 KiB), and serves it only through
  `GET /api/v1/git/operations/output?id=<operation-id>`. The response carries the output and a
  `truncated` flag.
- **Shared redaction ->** Preview and full output both pass through the same credential redaction and
  truncation marker. A detail response must never contain credential material that the preview
  would have hidden.
- **Inline rendering ->** The Changes commit feedback and the Branches Git activity strip render at
  most the first two lines of an operation. The full output and metadata live in a modal opened by a
  per-entry Details button.
- **CLI failures ->** A CLI command that waits for a failed operation reads the detail endpoint for
  its error message, falling back to the status preview when the detail request cannot be completed.
- **Lifetime ->** Operation history and full output are in memory only. They disappear on restart;
  the history store never records Git operation output.
