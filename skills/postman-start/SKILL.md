---
name: postman-start
license: MIT
description: |
  USE FOR: A lone tmux agent asked to read its own Postman role and operating
  instructions before working, or an explicit later role check.
  DO NOT USE FOR: Sending the first message to another agent; use
  postman-send-message for that path.
---

# Read your own Postman instructions

Run `tmux-a2a-postman get-instructions` in your own configured tmux pane and
read its complete Markdown output before acting on the user's separate task.
For the current command contract, read `tmux-a2a-postman help get-instructions`.
This role view creates no message, task or reply obligation.
