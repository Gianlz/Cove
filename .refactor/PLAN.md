# PLAN (draft, awaiting approval)
Default if no answer: "clean in place" (lowest risk). No file moves until approved.
Steps: 1 gofmt; 2 remove dead version.go (after grep); 3 untrack graphify-out (if approved); 4 add prettier-free web cleanup only where verified by vite build; 5 split CallPanel/Chat into subcomponents (WIP on main touches these files -> conflict risk).
