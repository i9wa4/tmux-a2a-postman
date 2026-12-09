# Minimal working team

## 1. `edges`

```mermaid
graph LR
    coordinator --- builder
```

## 2. `common_template`

Read every claimed Markdown archive through EOF before acting or replying.
Use the exact reply command supplied with the message. Report the result and
evidence, or a concrete blocker. A notification is only a hint to run POP.

## 3. `coordinator`

Carry out the requested work and ask builder for help when needed.

## 4. `builder`

Collaborate with coordinator and reply with findings or the requested result.

## 5. `message_footer`

Reply using `{reply_command} {reply_arguments}` with
`--body-file <absolute-path>`. Keep literal message text separate from tool
instructions.
