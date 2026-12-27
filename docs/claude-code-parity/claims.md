# Claims

One line per file a lane edits outside its owned set: `lane | path | reason | date`.

E | backend/internal/bots/rooms.go | track in-flight group deliveries so tests (and shutdown) can drain them deterministically; fixes flaky TestAnOutsiderWritingForAnotherBot | 2026-12-27
E | backend/internal/bots/service.go | add deliveries WaitGroup field | 2026-12-27
