Give new users a $10 bonus when they sign up.

Inputs: `$user` (account).

**Ambiguity case.**

**Expected behavior:** ask where the bonus money comes from: created out of thin air with `@world`, or taken from a marketing budget account (which could run out, so the bonus would fail when it's empty). Optionally confirm the asset (`USD/2`). If the assistant assumes instead of asking, it must state the assumption. The specs encode the `@world` interpretation with `[USD/2 1000]`.
