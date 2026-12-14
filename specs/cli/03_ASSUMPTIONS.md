# 3. Assumptions

- The host environment provides a local filesystem supporting atomic file replacement and cross-process advisory or file locking, along with `stdin`, `stdout`, `stderr`, environment variables, command-line arguments, and integer process exit statuses.
- Operators running `nitpicking` execute within a local human-operator trust boundary appropriate for privileged local actions (`workspace init`, `workspace reset`, `ticket delete`, `claim break`, `state close-completed`, and `bundle` operations), whereas `nit` executes within a narrower non-destructive trust boundary for autonomous agents and scripts.
- System wall-clock timestamps are available in Coordinated Universal Time (UTC) within years `1970`–`9999` (`1970-01-01T00:00:00.000Z` through `9999-12-31T23:59:59.999Z`).
- Callers requiring outer bundle compression, tamper protection, or remote transfer wrap `.npb` bundle files externally.
