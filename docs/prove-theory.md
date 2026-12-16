# The Numscript prover: theory and encoding

One document with the four study guides: SMT-LIB2 and how each IR instruction is encoded; proving properties of many scripts (invariants, induction, modal, dynamic and temporal logic); constrained Horn clauses; and an appendix on SAT/SMT internals and the μ-calculus. The same content is in the PDFs next to this file. SMT listings and verdicts marked as real output come from `numscript prove`, `numscript prove-system` and z3 5.5.0; anything marked *(not implemented)* or *(proposed syntax)* does not exist in numscript.

## Contents

1. [Guide 1 — SMT-LIB2 and the IR encoding](#guide-1--smt-lib2-and-the-ir-encoding)
2. [Guide 2 — Proving properties of many scripts](#guide-2--proving-properties-of-many-scripts)
3. [Guide 3 — Constrained Horn clauses](#guide-3--constrained-horn-clauses)
4. [Guide 4 — Inside SAT/SMT solvers, and the μ-calculus](#guide-4--inside-satsmt-solvers-and-the-μ-calculus)

# Guide 1 — SMT-LIB2 and the IR encoding

>
> **What this is.** The prover turns a script into one big logical formula, and z3 decides whether a property can be false. The formula is written in **SMT-LIB2**, the parenthesised "Lisp" you see in `--emit-smt`. This guide has three parts:
>
> 1. **Part I** teaches every SMT-LIB2 construct the prover emits, and nothing else. Each one is shown in math first, then in SMT-LIB2.
> 2. **Part II** explains the conventions the encoder follows: names, state, failures, branches and properties.
> 3. **Part III** goes through each instruction of the textual IR. For each one you get the IR, its meaning in math, and the exact SMT that the encoder emits for it.
>
> Every SMT listing and every verdict in this document is real output. It was produced by building the branch and running `numscript prove --emit-smt -` and z3 5.5.0. None of it was written by hand.
>

> **Key idea.**
>
> **The one idea to keep in mind.** The prover never runs the script on test data. It builds a formula $M$ (the *model*) that describes **every possible run**, over unknown initial balances and unknown variable values. To check a property $\varphi$, it asks z3:
>
> $$\text{is } M \wedge \neg\varphi \text{ satisfiable?}$$
>
> The answer **unsat** means no run breaks $\varphi$, so $\varphi$ is **valid**. The answer **sat** comes with concrete values that break $\varphi$, which is a **counterexample**. The prover then replays those values on the real VM to confirm them.

### Notation used in this guide

| Symbol | Meaning | SMT-LIB2 spelling |
| --- | --- | --- |
| $\beta_{a}$ | initial balance of account `a` in the asset at hand (an unknown) | `\|before(@a,USD/2)\|` |
| $\nu_{n}$ | value of script variable `$n` (an unknown) \vert  `\\vert var($n)\|` |
| $r_i^{p}$ | register `$ri` as written by instruction $p$ \vert  `$ri@p` |
| $b_a^{p}$ | running balance of `a` after instruction $p$ | `\|bal(@a,USD/2)@p\|` |
| $F_p$ | "the run fails at instruction $p$" | `fail@p` |
| $A_p$ | "the run is still alive (no failure yet) after $p$" | `alive@p` |
| $R_p$ | "control reaches this point", ignoring failures | `reach@p` |
| $c\ ?\ x : y$ | if $c$ then $x$ else $y$ | `(ite c x y)` |
| $\mathrm{max}_0(x)$ | $\max(0, x)$ | `(ite (< x 0) 0 x)` |
| $\lfloor x/d \rfloor$, $x \bmod d$ | Euclidean division and remainder | `(div x d)`, `(mod x d)` |

## Part I — SMT-LIB2, the language

### 1. Why a solver at all: validity is unsatisfiability

A formula with unknowns can be in one of three situations:

* **valid**: true for *every* value of the unknowns. Example: $x + 1 > x$.
* **satisfiable**: true for *some* value. Example: $x > 5$.
* **unsatisfiable**: true for *no* value. Example: $x > 5 \wedge x < 3$.

An SMT solver answers one question: *is this formula satisfiable, and if so, for which values?* To prove validity you use the duality

$$\varphi \text{ is valid} \iff \neg\varphi \text{ is unsatisfiable}.$$

> **Key idea.**
>
> This is why every problem the prover emits ends with `(assert (not property))`. The solver looks for a run that makes the property **false**:
>
> * `unsat`: no such run exists, so the property is **valid** (✓).
> * `sat`: z3 found one. Its values (initial balances, variable values) are the **counterexample** (×).
> * `unknown`: z3 gave up, which in practice means the timeout was hit (?).

### 2. S-expressions: reading prefix notation

SMT-LIB2 has no operator precedence and no infix notation. Every application is written `(operator arg1 arg2 ...)`. The math expression

$$2\,(x + y) \le 10$$

is written

```smt
(<= (* 2 (+ x y)) 10)
```

**How to read it.** Work from the inside out. Every opening `(` starts a function call, and the first word is the function. You can also draw it as a tree:

```text
        <=
       /  \
      *    10
     / \
    2   +
       / \
      x   y
```

> **Reading the output.**
>
> **Reading tip.** The rainbow colouring in this document gives the parentheses of each nesting level the same colour. To find the arguments of an operator, look for the closing parenthesis of the same colour. In your editor, a "rainbow brackets" extension does the same.

Translation table for everything the prover uses:

| Math | SMT-LIB2 | Notes |
| --- | --- | --- |
| $a + b$, $a + b + c$ | `(+ a b)`, `(+ a b c)` | `+` takes any number of arguments |
| $a - b$ | `(- a b)` | binary minus |
| $-a$ | `(- a)` | **unary** minus: the same symbol with one argument |
| $-5$ | `(- 5)` | ⚠ a bare `-5` is **not** a numeral |
| $3 \cdot a$ | `(* 3 a)` | one side must be a constant (see §8) |
| $\lfloor a / 3 \rfloor$ | `(div a 3)` | Euclidean division (see §6) |
| $a \bmod 3$ | `(mod a 3)` | always $\ge 0$ |
| $a < b$, $a \le b$ | `(< a b)`, `(<= a b)` | |
| $a > b$, $a \ge b$ | `(> a b)`, `(>= a b)` | the prover never prints these: it swaps the operands |
| $a = b$ | `(= a b)` | on Int: equality; on Bool: "if and only if" |
| $a \ne b$ | `(not (= a b))` | `distinct` exists, but the prover does not use it |
| $\neg p$ | `(not p)` | |
| $p \wedge q \wedge r$ | `(and p q r)` | n-ary |
| $p \vee q$ | `(or p q)` | n-ary |
| $p \Rightarrow q$ | `(=> p q)` | |
| $p \iff q$ | `(= p q)` | `=` on two Bools |
| $c\ ?\ x : y$ | `(ite c x y)` | "if-then-else" **expression** (§7) |

### 3. Lexical details that matter

**Numerals** are non-negative integers: `0`, `42`, `100000000`. A negative value is an application of unary minus, `(- 1)`. z3 prints models the same way: `(- 1)` means $-1$.

**Comments** run from `;` to the end of the line. The prover uses them as section labels, for example `; 18: $r9 = pull_account(...)` names the IR instruction that the next lines encode.

**Symbols** are the names of constants and functions. There are two kinds:

* A **simple symbol** is letters, digits (not first) and any of `~ ! @ $ % ^ & * _ - + = < > . ? /`. So `$r9@18`, `fail@20`, `alive@3.f`, `available@18` are **plain names**. The `$` and `@` have no special meaning to the solver.
* A **quoted symbol** is any text between bars: `|before(@src,USD/2)|`. The bars are needed because the name contains `(`, `,` or `:`. The bars are *not* part of the name: `|abc|` and `abc` are the same symbol.

> **Watch out.**
>
> ⚠ **`$r9@18` is one name.** It is not "register 9 at 18" to the solver. The meaning is a convention of the encoder (Part II §2). To z3 it is an opaque identifier, exactly like `x`.

**Keywords** start with a colon: `:produce-models`. They are only used in options.

### 4. Sorts: `Int` and `Bool`

The prover uses exactly two sorts (types):

* `Int`: the **mathematical integers** $\mathbb{Z}$. They are unbounded, so there is no overflow and no 64-bit limit. This matches Numscript, whose amounts are big integers.
* `Bool`: $\{\text{true}, \text{false}\}$, written `true` and `false`.

There are no strings, no rationals and no arrays in the emitted problems. Strings and portions are handled by the encoder in Go and never reach the solver (Part II §4).

### 5. The commands

An SMT-LIB2 file is a list of **commands**, run in order. The prover uses these:

#### `set-logic` and `set-option`

```smt
(set-logic QF_LIA)
(set-option :produce-models true)
```

`QF_LIA` tells the solver which fragment of logic to expect (§8). `:produce-models true` asks it to remember a satisfying assignment so that `get-value` can read it.

#### `declare-const`: an unknown

$$\text{declare } x \in \mathbb{Z}$$

```smt
(declare-const |before(@src,USD/2)| Int)
```

This introduces a **free unknown**. The solver may pick *any* value for it. Every `declare-const` is a quantity the property is checked over. In the prover only two kinds of thing are unknowns: **initial balances** and **script variables**.

#### `define-fun` with no arguments: a name for an expression

$$\text{let } a_{18} := \mathrm{max}_0(\beta_{src})$$

```smt
(define-fun available@18 () Int (ite (< |before(@src,USD/2)| 0) 0 |before(@src,USD/2)|))
```

The shape is `(define-fun NAME () SORT BODY)`. The `()` is the empty parameter list. This is **not** a new unknown and **not** a constraint. It is a **macro**: the name is an abbreviation that the solver replaces by its body.

> **Key idea.**
>
> **`declare-const` vs `define-fun`.** This is the most important distinction in this guide.
>
> * `declare-const x`: x is *free*. The solver chooses it.
> * `define-fun y () Int e`: y *is* $e$. The solver has no choice to make about y.
>
> A prover problem is a few `declare-const` lines (the inputs) followed by hundreds of `define-fun` lines. Every intermediate value of the run is a function of the inputs, so the whole run is a **directed acyclic graph** (DAG) of definitions over the inputs. A name defined once is shared, so a big expression is never copied.

#### `assert`: a constraint

$$\text{require } \psi$$

```smt
(assert (not property))
```

This adds a Bool formula that **must hold**. The solver looks for values of the unknowns that satisfy *all* assertions together. The prover asserts only three kinds of thing:

1. the negated property,
2. the domain $0 \le \nu < n$ of an account or string variable (Part II §11),
3. in `prove-system`, the invariants on the state before the run (Part II §13).

#### `check-sat`, `get-value`

```smt
(check-sat)
(get-value (|before(@src,USD/2)| success fail@7))
```

`check-sat` answers `sat`, `unsat` or `unknown`. After `sat`, `get-value` prints the value of each listed term in the model that was found. The prover's driver appends both commands itself (`smt.Solver.CheckSat`). That is why an `--emit-smt` file ends at `(assert (not property))`.

#### `push` and `pop`

`(push 1)` saves the assertion stack and `(pop 1)` restores it. The prover does **not** use them: each check runs a fresh z3 process. You may still find them handy when you experiment by hand.

### 6. Integer arithmetic, and the trap in `div` and `mod`

`+`, `-` and unary `-` behave as in school. `div` and `mod` are **Euclidean**: the remainder is never negative.

$$a = d\cdot(a \operatorname{div} d) + (a \operatorname{mod} d), \qquad 0 \le a \bmod d < |d|$$

For a positive divisor $d$, `(div a d)` is $\lfloor a/d\rfloor$, rounded towards $-\infty$ and **not** towards 0. This is real z3 output:

```smt
(get-value ((div 7 2) (mod 7 2) (div (- 7) 2) (mod (- 7) 2) (div 7 (- 2)) (mod 7 (- 2))))
```
```text
sat
(((div 7 2) 3)
 ((mod 7 2) 1)
 ((div (- 7) 2) (- 4))
 ((mod (- 7) 2) 1)
 ((div 7 (- 2)) (- 3))
 ((mod 7 (- 2)) 1))
```

> **Watch out.**
>
> ⚠ $-7 \operatorname{div} 2 = -4$, not $-3$ as in Go's `/` or C. This matches Go's `big.Int.Div`/`Mod` and the VM's `portion_to_int`, which floors. The prover only ever divides by a **positive constant**, so you can always read `(div x d)` as $\lfloor x/d \rfloor$.

### 7. `ite`: the workhorse

`(ite c x y)` is an **expression**, not a statement. Its value is $x$ when $c$ holds and $y$ otherwise. Both branches have the same sort. Everything that "branches" in a run becomes an `ite`. The building blocks the encoder makes from it (`smt/term.go`):

| Math | SMT-LIB2 emitted |
| --- | --- |
| $\mathrm{max}_0(x) = \max(0, x)$ | `(ite (< x 0) 0 x)` |
| $\min(a, b)$ | `(ite (< a b) a b)` |
| $\max(a, b)$ | `(ite (< a b) b a)` |
| $c\ ?\ \text{true} : \text{false}$ | `c` (folded) |

A chain of `ite` is a case split:

$$v = \begin{cases} v_1 & \text{if } g_1\\ v_2 & \text{else if } g_2 \\ v_3 & \text{otherwise}\end{cases} \qquad\leadsto\qquad \texttt{(ite g1 v1 (ite g2 v2 v3))}$$

You will see this shape at every label where paths join (Part II §7), and wherever an account variable picks among its candidate accounts (Part II §11).

### 8. The logic `QF_LIA`

`QF_LIA` means **Q**uantifier-**F**ree **L**inear **I**nteger **A**rithmetic:

* **Quantifier-free**: no $\forall$ and no $\exists$ inside the formula. Every unknown is implicitly "for all" through the validity trick of §1. The property language's `forall @x in @users:*` is expanded by the prover into a finite conjunction *before* it reaches the solver (Part II §10).
* **Linear**: you may multiply by a **constant** ($3x$) but not multiply two unknowns ($x\cdot y$). The same holds for `div` and `mod`, whose divisor must be a constant.
* **Integer**: everything is in $\mathbb{Z}$.

`QF_LIA` is **decidable**: z3 always answers `sat` or `unsat` in the end. So `unknown` in practice only means "timed out". If you multiply two unknowns, z3 rejects the problem:

```smt
(set-logic QF_LIA)
(declare-const x Int)
(declare-const y Int)
(assert (= (* x y) 6))
```
```text
(error "line 4 column 21: logic does not support nonlinear arithmetic")
```

> **Key idea.**
>
> This is why the encoder rejects `mul_portion` of two non-constant portions, and `mk_portion` with a variable denominator ("nonlinear portion arithmetic"). It is also why the property language accepts `*`, `/` and `%` only with a literal operand.

### 9. Three sessions with z3 to try yourself

Save a session to a file and run `z3 -in < file.smt2`, or paste it into an interactive `z3 -in`.

**(a) Find values.** Solve $x + y = 10 \wedge x > y$.

```smt
(set-logic QF_LIA)
(set-option :produce-models true)
(declare-const x Int)
(declare-const y Int)
(assert (= (+ x y) 10))
(assert (> x y))
(check-sat)
(get-value (x y))
```
```text
sat
((x 6)
 (y 4))
```

**(b) Prove something.** Claim: $\forall x.\ \mathrm{max}_0(x) \ge 0$. Assert the negation and expect `unsat`:

```smt
(set-logic QF_LIA)
(declare-const x Int)
(define-fun max0 () Int (ite (< x 0) 0 x))
; claim: max0 >= 0 for every x.  Assert the negation:
(assert (not (>= max0 0)))
(check-sat)
```
```text
unsat
```

**(c) A real prover problem.** This one comes from `internal/prove/examples/check.ir`: pull up to 100 from `@src`, fail unless the whole 100 came. The property is "the run always succeeds". The file emitted by `--emit-smt`, plus the two lines the driver adds, gives:

```text
sat
((|before(@src,USD/2)| (- 1))
 (success false)
 (fail@7 true))
```

So the property is *not* valid: with $\beta_{src} = -1$, the check at instruction 7 fails.

### 10. Cheat sheet: Part I on one page

>
> | You see | Read it as |
> | --- | --- |
> | `(declare-const X Int)` | $X$ is an unknown integer; the result must hold for all $X$ |
> | `(define-fun N () S E)` | $N :\equiv E$, a name for an expression and not a constraint |
> | `(assert P)` | $P$ must hold |
> | `(check-sat)` → `unsat` | no assignment satisfies the assertions, so the property is **valid** |
> | `(check-sat)` → `sat` | a counterexample exists; read it with `get-value` |
> | `(ite c a b)` | $c\ ?\ a : b$ |
> | `(- 5)` / `(- x)` / `(- x y)` | $-5$ / $-x$ / $x - y$ |
> | `(div x 3)` | $\lfloor x / 3\rfloor$, floored |
> | `(=> p q)` | $p \Rightarrow q$ |
> | `(= p q)` on Bool | $p \iff q$ |
> | `\|...\|` | a quoted name; the bars are not part of it |
> | `; ...` | a comment |
>

## Part II — How the prover uses SMT

### 1. The pipeline

```text
 .num ──CompileToIR──▶ []ir.Instr ◀──ir.Parse── .ir
                          │
                 Typecheck, Assemble, vm.Verify   (forward jumps only, every register defined)
                          │
                 encode.Encode  ──▶  the model M  (declare-const + define-fun DAG + outputs)
                          │
   property ──parse/typecheck/Expand/Lower──▶ (define-fun property () Bool …)
                          │
               M + (assert (not property)) + (check-sat) + (get-value …)  ──▶ z3
                          │
          unsat ⇒ valid      sat ⇒ replay on the real VM ⇒ counterexample (or tool-bug)
```

> **Key idea.**
>
> **Why one pass is enough.** The VM only allows **forward jumps**, so the program cannot loop, and text order is a valid execution order. The encoder walks the instructions once, top to bottom, and keeps a *symbolic state* (§3). It is symbolic execution of every path at once, with paths merged at every label.

### 2. Naming: every write gets a fresh name (SSA)

When an instruction writes something, the encoder creates a `define-fun` named after **what** was written and **where** (the instruction index $p$, counted from 0 and including labels). A register written twice gets two names. This is *static single assignment* (SSA) form.

| Name | Math | Meaning |
| --- | --- | --- |
| `\|before(@a,X)\|` | $\beta_a$ | **input**: initial balance |
| `\|var($n)\\vert ` \vert  $\nu_n$ | **input**: number var, or candidate index of an account/string var |
| `$rN@p` \vert  $r_N^{p}$ \vert  register N written at $p$ |
| `\|bal(@a,X)@p\|` | $b_a^{p}$ | running balance of `a` after $p$ |
| `available@p` | $\text{av}_p$ | what a pull at $p$ could take |
| `fail@p` | $F_p$ | the run fails at $p$ |
| `alive@p` | $A_p$ | no failure has happened up to and including $p$ |
| `reach@p.t` / `reach@p.f` | $R_p^{\top}, R_p^{\bot}$ | control takes / does not take the jump at $p$ |
| `reach@p`, `alive@p` at a label | $R_p, A_p$ | the same after a merge |
| `\|take#s@p\|`, `\|rem#s@p\|`, `\|slot#s@p\|` | $t, \rho, q$ | capped send at $p$ drawing from the slot pulled at $s$ |
| `\|sent(@a,X)@p\|` … | | running totals, at $p$ |
| `\|bal(@a,X)#s@p\|` | | balance after `mark_rewind` at $p$ repays the slot pulled at $s$ |
| `mark#c@p` | | "the open region was opened by the `mark_push` at $c$" |
| `fails`, `success`, `\|sent(…)\|`, `\|received(…)\|`, `\|after(…)\|`, `\|moved(…)\|` | | **outputs** (§8) |
| `property` | $\varphi$ | the property |

> **Reading the output.**
>
> **Leaves are never named.** If a computed value is a literal or a single symbol, the encoder does *not* emit a `define-fun`: it reuses the literal or symbol (`Script.Define` aliases leaves). So `int_copy`, `str_copy`, a constant load, or a `balance` that only reads $\beta_a$ produce **no line at all**. When an instruction seems to be missing from the SMT, this is usually why.

### 3. The symbolic state

At each point the encoder holds, for the current path (`encode/state.go`):

* `regs`: each register's value. For int and bool registers this is an SMT term. String registers hold a (guarded) Go string and portion registers hold a Go *linear form*; neither is an SMT term (§4).
* `bal[k]`: the running balance of each (account, asset) pair $k$. Until the first write it is the input $\beta_k$.
* `slots`: the **funding queue**. Each `pull_account` adds a slot (which accounts, and how much is still queued).
* `sent`, `recv`, `moved`: running totals of postings.
* `asset`: the current asset. It must be a constant.
* `marks`: the stack of open `mark_push` regions.
* `reach`, `alive`: the path condition (§6, §7).
* `excluded`: the candidate values of string variables that this path has ruled out.

### 4. Constant folding is load-bearing

The term constructors in `smt/term.go` simplify as they build. For example:

$$3 + 4 \to 7,\quad x + 0 \to x,\quad x - x \to 0,\quad 1 < 2 \to \text{true},\quad \text{true} \wedge p \to p,\quad \text{false} \vee p \to p,$$
$$\text{true}\ ?\ a : b \to a,\quad c\ ?\ a : a \to a,\quad \neg\neg p \to p,\quad \mathrm{max}_0(x) \to x \text{ when } x \text{ is known} \ge 0 .$$

Consequences you will notice everywhere:

* **Strings are never SMT terms.** Account names and assets are constants, so `"users:" + "alice"` is computed in Go and `str_eq("src", "world")` folds to `false`. The compiled `@world` check then disappears: the jump becomes unconditional or dead and its arm is skipped. The account name ends up *inside a symbol name*, as in `|before(@users:alice,USD/2)|`.
* **Portions are never SMT terms.** A portion register is an exact rational linear form $c_0 + \sum c_i t_i$ ($c_i \in \mathbb{Q}$, $t_i$ Int terms), kept in Go. Only when a portion crosses into Int (`portion_to_int`, a comparison, an assertion) does it become SMT. The encoder multiplies by the common denominator $D$ so that everything stays integral:
$$\lfloor f \rfloor = \left\lfloor \frac{D\cdot f}{D} \right\rfloor \leadsto \texttt{(div } D f\texttt{ } D\texttt{)}, \qquad f < g \iff D\,(f-g) < 0 .$$
* **A failure that is certain kills the path.** If a failure condition folds to `true`, the path is marked *dead* and later instructions on it are not encoded.

### 5. Failures: `fail@p`, `alive@p`, `fails`

An instruction that can abort the run (a check, an assertion, an uncapped pull, funds left queued) with condition $c$ produces

$$F_p = A_{\text{prev}} \wedge c, \qquad A_p = A_{\text{prev}} \wedge \neg c .$$

```smt
(define-fun fail@7 () Bool (and alive@3 (not (= $r4@6 |var($int0)|))))
(define-fun alive@7 () Bool (and alive@3 (= $r4@6 |var($int0)|)))
```

Because each $F_p$ is guarded by "no earlier failure", **at most one** $F_p$ is true in any model. That one names *the* failing instruction in a counterexample. At the end:

$$\textit{fails} = \bigvee_p F_p, \qquad \textit{success} = \neg\,\textit{fails}.$$

The ledger commits a transaction whole or not at all, so every output is **masked**: on failure, nothing moved (§8).

### 6. Branches: `jmp_if_true`, `jmp_if_false`, `jmp`

For a conditional jump at $p$ on condition $c$ (negated for `jmp_if_false`), the state is **cloned**:

* the *taken* copy gets $R_p^{\top} = R \wedge c$ and $A_p^{\top} = A \wedge c$, and is parked on the target label;
* the *fall-through* copy continues with $R_p^{\bot} = R \wedge \neg c$ and $A_p^{\bot} = A \wedge \neg c$.

If $c$ folds to a constant, there is no clone. One side is simply dead. An unconditional `jmp` parks the current state and makes the fall-through dead.

### 7. Labels: merging paths with `ite`

At a label, the fall-through state and all parked states are **merged**. With live incoming edges $1..n$ and reach guards $R^{(i)}$:

$$R = \bigvee_i R^{(i)}, \qquad A = \bigvee_i A^{(i)}, \qquad v = \begin{cases} v^{(1)} & \text{if } R^{(1)}\\ \;\vdots \\ v^{(n)} & \text{otherwise} \end{cases}$$

This holds for every register, balance, slot and total that differs between edges. The `ite` chain uses the **reach** guards, not the alive guards.

> **Key idea.**
>
> **Why two path conditions.** `reach` says which way control flowed. It is a choice made by conditions on data, and exactly one incoming edge has $R^{(i)}$ true. That is what an `ite` needs to select a value. `alive` additionally says "and nothing has failed yet", which is what the failure flags need. A path can be reached and dead at the same time, for example after a failed `check_enough_funds` that only the `fails` output records.

### 8. The outputs block

After the last instruction comes the "funds left in the queue" check at the end of the run (§III.F). Then the encoder emits the outputs for every pair $k$:

$$\textit{sent}_k = \textit{fails}\ ?\ 0 : \textit{sent}^{\text{end}}_k,\qquad \textit{received}_k = \textit{fails}\ ?\ 0 : \textit{recv}^{\text{end}}_k,$$
$$\textit{after}_k = \beta_k + (\textit{received}_k - \textit{sent}_k), \qquad \textit{moved}_{a\to b} = \textit{fails}\ ?\ 0 : \textit{moved}^{\text{end}}_{a\to b}.$$

```smt
; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@20)
(define-fun success () Bool (not fails))
(define-fun |sent(@src,USD/2)| () Int (ite fails 0 $r9@18))
(define-fun |received(@src,USD/2)| () Int 0)
(define-fun |after(@src,USD/2)| () Int (+ |before(@src,USD/2)| (- |received(@src,USD/2)| |sent(@src,USD/2)|)))
```

> **Watch out.**
>
> ⚠ **`after` is built from the totals, not from the running balance `bal`.** The running balance is internal. It is what a later pull or `balance()` sees, and it includes `save` reservations, which are not postings. So `after` ignores `save`, and a failed run has $\textit{after} = \beta$.

### 9. Properties: lowering, negation, the driver

A property is parsed, typechecked, has its `forall` expanded (§10) and is then **lowered** to one Bool term (`prop/lower.go`):

| Property | Lowered to |
| --- | --- |
| `before(@a, X)`, `after`, `sent`, `received`, `moved(@a,@b,X)` | the corresponding input or output symbol |
| `delta(@a, X)` | $\textit{after}_a - \beta_a$ |
| `success` / `fails` | `success` / `(not success)` |
| `$n` (number var) \vert  $\nu_n$ = `\\vert var($n)\|` |
| `x > y` / `x >= y` | `(< y x)` / `(<= y x)`: the operands are **swapped** |
| `x != y` | `(not (= x y))` |
| `min(x,y)`, `max(x,y)` | `ite` (Part I §7) |
| `x / 3`, `x % 3` | `(div x 3)`, `(mod x 3)` |

Then the problem gets the property block:

```smt
; property dest_credited: success => after(@dest, USD/2) == before(@dest, USD/2) + 100
(define-fun property () Bool (=> success (= |after(@dest,USD/2)| (+ |before(@dest,USD/2)| 100))))
(assert (not property))
```

The driver appends `(check-sat)` and a `(get-value …)` of every input and output. If the answer is `sat`, the inputs are read back from the model and **replayed on the real VM** (`encode.Replay`). The VM run must agree with the model on every output, and the property must actually be false on the VM run. Only then is the result reported as a counterexample. Otherwise it is reported as `tool-bug`, a bug in the prover.

**Vacuity.** A valid property $A \Rightarrow B$ costs one more `check-sat`: the model plus `(assert A)`. If that is `unsat`, no run satisfies the premise, and the result is reported as `vacuous` rather than plain valid.

### 10. `forall` over accounts

`forall @x in P: ψ` must be at the top of a formula. It is expanded into a conjunction over:

* every account named by the script or the property that matches the pattern $P$,
* **one generic account** that stands for "every other matching account". It is named after the pattern, for example `@users:*` or `@<any>`. No script touches it.

Real example on `simple-send.num`, with `forall @x in accounts: @x != @src => sent(@x, USD/2) == 0`:

```smt
; property f: (true => sent(@dest, USD/2) == 0) and (false => sent(@src, USD/2) == 0) and (true => sent(@<any>, USD/2) == 0)
(define-fun property () Bool (and (= |sent(@dest,USD/2)| 0) (= |sent(@<any>,USD/2)| 0)))
```

In math the formula is

$$\bigwedge_{x \in \{dest,\ src,\ \langle any\rangle\}} \big(x \ne src \Rightarrow \textit{sent}_x = 0\big).$$

The account comparisons folded to `true` and `false`, and the `false => …` conjunct vanished.

### 11. Account and string variables: candidates

An `account` or `string` var cannot be an SMT string, because the solver sees no strings at all. Instead it is an **Int index into a finite list of candidate values**, one per class of values that the script or properties can tell apart:

$$\nu_{src} \in \{0, 1, \dots, n-1\}, \qquad \text{candidate } i \in \{\texttt{world}, \texttt{fresh0}, \dots, \texttt{""}\}$$

```smt
(declare-const |var($src)| Int) ; $src is one of 3 candidates
(assert (and (<= 0 |var($src)|) (< |var($src)| 3)))
```

> **Key idea.**
>
> This `assert` is the **domain** of the variable, not an assumption. `fresh0` stands for any account that nobody names. `""` stands for any string that is not a valid account name. `prove.md` has the proof that one candidate per class covers every value.

A string built from a variable carries a list of *alternatives*, each guarded by a *choice* $\nu = i$. Every operation that reads an account is guarded by these choices. Reading a balance becomes an `ite` chain:

$$b_{\$src} = \begin{cases} \beta_{world} & \nu_{src} = 0 \\ \beta_{fresh0} & \nu_{src} = 1\\ \beta_{fresh1} & \text{otherwise}\end{cases}$$

```smt
(define-fun property () Bool (=> (and success (< 0 |var($n)|) (not (= |var($src)| 0)))
  (<= |var($n)| (ite (= |var($src)| 0) |before(@world,USD/2)| (ite (= |var($src)| 1) |before(@fresh0,USD/2)| |before(@fresh1,USD/2)|)))))
```

That is the property `success and $n > 0 and $src != @world => before($src, USD/2) >= $n` on `account-var.num`. The atom `$src != @world` became `(not (= |var($src)| 0))`, because candidate 0 is `world`.

### 12. What the solver never sees

Metadata reads, colors, scopes, `asset`/`monetary`/`portion` variables and the shape or order of postings are not modeled. A script that uses them is rejected before encoding with `cannot prove: unsupported …`. `set_tx_meta` and `set_account_meta` are accepted and ignored, because they change no balance.

### 13. `prove-system`: induction in SMT

An invariant $I$ over ledger states (`bal(@a, X)`) is proved by induction:

* **Base**: $I$ holds when every balance is 0. This is evaluated in Go, without the solver.
* **Step**: for every script $S$, the following must be unsatisfiable:
$$M_S \;\wedge\; \bigwedge_j I_j[\textit{bal} := \beta] \;\wedge\; \neg I[\textit{bal} := \textit{after}]$$

Real emitted problem (`weak.spec`, script `withdraw.num`: send 50 from `@users:bob` to `@world`):

```smt
; hypothesis: every invariant holds before the run
; inv users_non_negative: forall @u in @users:*: bal(@u, USD/2) >= 0
(assert (and (<= 0 |before(@users:alice,USD/2)|) (<= 0 |before(@users:bob,USD/2)|) (<= 0 |before(@users:*,USD/2)|)))
; inv fees_non_negative: bal(@fees, USD/2) >= 0
(assert (<= 0 |before(@fees,USD/2)|))
; inv world_only_issues: bal(@world, USD/2) <= 0
(assert (<= |before(@world,USD/2)| 0))

; goal: inv world_only_issues holds after the run
(assert (not (<= |after(@world,USD/2)| 0)))
```

This one is `sat` (a counterexample to induction): $\beta_{bob} = 51$, $\beta_{world} = 0$, after which `@world` holds $+50$. Such a state is unreachable, but the invariants alone do not exclude it. Adding the `conservation` invariant (`wallet.spec`) excludes it.

## Part III — Each IR instruction and its SMT

Every example below is a small IR program, run with

```text
numscript prove <case>.ir --prop '<property>' --emit-smt -
```

The two header lines (`set-logic`, `set-option`) are omitted. In the outputs block the `after(…)` lines are omitted: they always have the same shape, $\textit{after}_k = \beta_k + (\textit{received}_k - \textit{sent}_k)$. An IR input has no declarations, so its variables are named by pool slot: `load_var<int>(0)` is `$int0`, symbol `|var($int0)|`, and `load_var<str>(0)` is `$str0`.

### A. Constants and variables

#### Constants: `$d = 42`, `$d = "USD/2"`, `$d = true`, `$d = false`

$$r := 42,\quad r := \texttt{"USD/2"},\quad r := \text{true},\quad r := \text{false}$$

A constant is stored in the register as a literal. It costs **no** SMT line. It appears inline, already folded, wherever it is used:

**IR** (`const.ir`)

```ir
  $x = 42
  $s = "USD/2"
  $t = true
  $f = false
  $n = load_var<int>(0)
  $y = $n + $x
```

**Property**

```text
prop p: $int0 + 42 > $int0
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(define-fun $r5@5 () Int (+ |var($int0)| 42))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: $int0 + 42 > $int0
(define-fun property () Bool (< |var($int0)| (+ |var($int0)| 42)))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          15ms

1 valid
```

> **Reading the output.**
>
> Only instruction 5 (`$y = $n + $x`) produced a line, `$r5@5`, with `42` inlined. The property `$int0 + 42 > $int0` became `(< |var($int0)| (+ |var($int0)| 42))`, with `>` turned into a swapped `<`.

#### `load_var<int>(i)`

$$r := \nu_{i}\quad(\text{a free unknown, declared next to the balances})$$

**IR** (`loadvar_int.ir`)

```ir
  $a = load_var<int>(0)
  $b = load_var<int>(1)
```

**Property**

```text
prop p: $int0 >= $int1
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(declare-const |var($int1)| Int)

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: $int0 >= $int1
(define-fun property () Bool (<= |var($int1)| |var($int0)|))
(assert (not property))
```

**Verdict**

```text
× p  counterexample 14ms

× p: $int0 >= $int1
  initial balances:
    | Account | Scope | Asset | Color | Balance |
  variables:
    $int0 = 0
    $int1 = 1
  outcome: success
  atoms:
    $int0 = 0
    $int1 = 1

1 counterexample
```

The register *is* the input symbol, which is a leaf, so there is no `define-fun`. The `declare-const` lines are the inputs. The counterexample shows that a number var ranges over **all** of $\mathbb{Z}$, negative values included.

#### `load_var<str>(i)`: see §G (account and string vars).

### B. Integer arithmetic

#### `add_int` / `sub_int` (`$d = $l + $r`, `$d = $l - $r`, `$d += $r`, `$d -= $r`)

$$r_d^{p} := r_l + r_r, \qquad r_d^{p} := r_l - r_r$$

**IR** (`addsub.ir`)

```ir
  $a = load_var<int>(0)
  $b = load_var<int>(1)
  $s = $a + $b
  $d = $a - $b
  $a += $b
  $a -= $b
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(declare-const |var($int1)| Int)
(define-fun $r2@2 () Int (+ |var($int0)| |var($int1)|))
(define-fun $r3@3 () Int (- |var($int0)| |var($int1)|))
(define-fun $r0@4 () Int (+ |var($int0)| |var($int1)|))
(define-fun $r0@5 () Int (- $r0@4 |var($int1)|))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
✓ p  valid          15ms

1 valid
```

> **Reading the output.**
>
> SSA in action: `$a += $b` writes register 0 again, so it gets a *new* name `$r0@4`, and `$a -= $b` gets `$r0@5`. The encoder does not simplify $(x+y)-y$ to $x$, but z3 does that trivially.

#### `neg_int`, `int_copy`

$$r := -a, \qquad r := a$$

**IR** (`neg_copy.ir`)

```ir
  $a = load_var<int>(0)
  $n = neg_int($a)
  $c = int_copy($n)
  $k = 5
  $m = neg_int($k)
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(define-fun $r1@1 () Int (- |var($int0)|))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
✓ p  valid          15ms

1 valid
```

Unary minus is `(- x)`. `int_copy` of a named value is just that name, so it emits nothing. `neg_int` of the constant 5 folds to $-5$, so it also emits nothing.

#### Comparisons: `lt_int`, `eq_int`, `is_zero`, `not`, `bool_copy`

$$\textit{lt} := a < b,\quad \textit{eq} := a = b,\quad z := (a = 0),\quad \neg z,\quad \text{copy}$$

**IR** (`cmp.ir`)

```ir
  $a = load_var<int>(0)
  $b = load_var<int>(1)
  $lt = lt_int($a, $b)
  $eq = eq_int($a, $b)
  $z = is_zero($a)
  $nz = not($z)
  $c = bool_copy($nz)
  $one = 1
  $two = 2
  $folded = lt_int($one, $two)
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(declare-const |var($int1)| Int)
(define-fun $r2@2 () Bool (< |var($int0)| |var($int1)|))
(define-fun $r3@3 () Bool (= |var($int0)| |var($int1)|))
(define-fun $r4@4 () Bool (= |var($int0)| 0))
(define-fun $r5@5 () Bool (not $r4@4))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
✓ p  valid          15ms

1 valid
```

Bool registers are ordinary `Bool` terms. `is_zero(a)` is `(= a 0)`. `bool_copy` emits nothing. `lt_int(1, 2)` folds to `true` and emits nothing. The compiler's `max(0, amount)` diamond collapses this way when the amount is a constant.

### C. Strings (always constants by the time they matter)

#### `add_string`, `str_copy`, `str_eq`, `int_to_string`, `monetary_to_string`

$$\texttt{"users:"} \mathbin{+\!\!+} \texttt{"alice"} = \texttt{"users:alice"},\qquad \texttt{"users:alice"} \overset{?}{=} \texttt{"world"} \to \text{false}$$

All of these are computed in Go. Below, the `str_eq` result feeds a `jmp_if_true` that would skip a pull. Because it folded to `false`, the jump is never taken and **no branch is encoded at all**:

**IR** (`strings.ir`)

```ir
  $users = "users:"
  $id = "alice"
  $acc = add_string($users, $id)
  $acc2 = str_copy($acc)
  $world = "world"
  $isworld = str_eq($acc2, $world)
  $n = 7
  $txt = int_to_string($n)
  $asset = "USD/2"
  $m = monetary_to_string($asset, $n)
  jmp_if_true($isworld, #end)
  set_current_asset($asset)
  $cap = 10
  $zero = 0
  $pulled = pull_account(account: $acc2, cap: $cap, overdraft: $zero)
  $dest = "shop"
  send_to_account(account: $dest)
#end
```

**Property**

```text
prop p: success => received(@shop, USD/2) <= 10
```

**Emitted SMT**

```smt
(declare-const |before(@shop,USD/2)| Int)
(declare-const |before(@users:alice,USD/2)| Int)
; 14: $r12 = pull_account(account: $r3, cap: $r10, overdraft: $r11)
(define-fun available@14 () Int (ite (< |before(@users:alice,USD/2)| 0) 0 |before(@users:alice,USD/2)|))
(define-fun $r12@14 () Int (ite (< 10 available@14) 10 available@14))
(define-fun |bal(@users:alice,USD/2)@14| () Int (- |before(@users:alice,USD/2)| $r12@14))
; 16: send_to_account(account: $r13)
(define-fun |bal(@shop,USD/2)@16| () Int (+ |before(@shop,USD/2)| $r12@14))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@shop,USD/2)| () Int 0)
(define-fun |received(@shop,USD/2)| () Int (ite fails 0 $r12@14))
(define-fun |sent(@users:alice,USD/2)| () Int (ite fails 0 $r12@14))
(define-fun |received(@users:alice,USD/2)| () Int 0)
(define-fun |moved(@users:alice,@shop,USD/2)| () Int (ite fails 0 $r12@14))

; property p: success => received(@shop, USD/2) <= 10
(define-fun property () Bool (=> success (<= |received(@shop,USD/2)| 10)))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          29ms

1 valid
```

> **Key idea.**
>
> None of the string instructions produced a line. Their only trace is the account name inside the symbols: `|before(@users:alice,USD/2)|`. If a string is *not* a constant where an account or an asset is needed (for example the text of a symbolic number, as in `@users:$n`), the encoder refuses with "the value of string register $rN is not a constant". The exception is a string built from an account or string variable (§G).

### D. Portions (exact rationals, kept in Go)

#### `mk_portion`, `int_to_portion`, `mul_portion`, `portion_to_int`, `add_portion`, `sub_portion`, `portion_copy`, `portion_to_string`

A portion register is a linear form over $\mathbb{Q}$. Walking the example:

$$\tfrac13 = \texttt{mk\_portion}(1,3), \quad \nu = \texttt{int\_to\_portion}(\nu), \quad \textit{share} = \tfrac13 \cdot \nu = \tfrac{\nu}{3}, \quad \texttt{portion\_to\_int}(\textit{share}) = \left\lfloor \tfrac{\nu}{3}\right\rfloor$$

$$\textit{sum} = \tfrac13 + \tfrac13 = \tfrac23, \qquad \textit{diff} = \nu - \tfrac23, \qquad \texttt{portion\_to\_string}(\tfrac13) = \texttt{"1/3"}$$

**IR** (`portion.ir`)

```ir
  $n = load_var<int>(0)
  $one = 1
  $three = 3
  $third = mk_portion($one, $three)
  $amt = int_to_portion($n)
  $share = mul_portion($third, $amt)
  $int = portion_to_int($share)
  $half = mk_portion($one, $three)
  $sum = add_portion($third, $half)
  $diff = sub_portion($amt, $sum)
  $cp = portion_copy($diff)
  $txt = portion_to_string($third)
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(define-fun $r6@6 () Int (div |var($int0)| 3))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
✓ p  valid          16ms

1 valid
```

Only `portion_to_int` produced SMT: $\lfloor \nu/3 \rfloor$ is `(div |var($int0)| 3)`. Everything else stayed a Go linear form, with no line.

> **Watch out.**
>
> ⚠ **Linearity rules.** `mul_portion` needs at least one constant side. `mk_portion` needs a constant denominator. Otherwise the result is rejected as unsupported: "nonlinear portion arithmetic".

#### `lt_portion`, `eq_portion`

For linear forms $f, g$ with common denominator $D > 0$:

$$f < g \iff D(f - g) < 0, \qquad f = g \iff D(f-g) = 0.$$

With $p = \nu/2$ and $q = 1$: $p - q = \frac{\nu}{2} - 1$, $D = 2$, numerator $\nu - 2$.

**IR** (`portion_cmp.ir`)

```ir
  $n = load_var<int>(0)
  $two = 2
  $p = mk_portion($n, $two)
  $one = 1
  $q = int_to_portion($one)
  $lt = lt_portion($p, $q)
  $eq = eq_portion($p, $q)
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(define-fun $r5@5 () Bool (< (+ (- 2) |var($int0)|) 0))
(define-fun $r6@6 () Bool (= (+ (- 2) |var($int0)|) 0))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
✓ p  valid          13ms

1 valid
```

`(+ (- 2) |var($int0)|)` is $-2 + \nu$.

#### `assert_non_negative_portion`, `assert_leftover`, `assert_leftover_exact`

With $p = \nu/4$ and leftover $\ell = 1 - \nu/4$, numerator $4 - \nu$:

$$F_3 = \nu < 0,\qquad F_7 = A_3 \wedge (4 - \nu < 0), \qquad F_8 = A_7 \wedge (4 - \nu \ne 0)$$

**IR** (`portion_asserts.ir`)

```ir
  $n = load_var<int>(0)
  $four = 4
  $p = mk_portion($n, $four)
  assert_non_negative_portion($p)
  $one = 1
  $whole = int_to_portion($one)
  $left = sub_portion($whole, $p)
  assert_leftover($left)
  assert_leftover_exact($left)
```

**Property**

```text
prop p: success => $int0 == 4
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(define-fun fail@3 () Bool (< |var($int0)| 0))
(define-fun alive@3 () Bool (not (< |var($int0)| 0)))
(define-fun fail@7 () Bool (and alive@3 (< (+ 4 (* (- 1) |var($int0)|)) 0)))
(define-fun alive@7 () Bool (and alive@3 (not (< (+ 4 (* (- 1) |var($int0)|)) 0))))
(define-fun fail@8 () Bool (and alive@7 (not (= (+ 4 (* (- 1) |var($int0)|)) 0))))
(define-fun alive@8 () Bool (and alive@7 (= (+ 4 (* (- 1) |var($int0)|)) 0)))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool (or fail@3 fail@7 fail@8))
(define-fun success () Bool (not fails))

; property p: success => $int0 == 4
(define-fun property () Bool (=> success (= |var($int0)| 4)))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          27ms

1 valid
```

The failure chain of Part II §5 is visible here: each `fail@p` is guarded by the previous `alive`. The property `success => $int0 == 4` is valid, because only $\nu = 4$ survives all three checks. `(* (- 1) x)` is $-x$.

#### `mk_portion` with denominator 0

The denominator is a constant 0, so the failure is certain: `fail@2` is `true`, and the path dies.

**IR** (`mk_portion_zero.ir`)

```ir
  $n = load_var<int>(0)
  $zero = 0
  $p = mk_portion($n, $zero)
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(define-fun fail@2 () Bool true)

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@2)
(define-fun success () Bool (not fails))

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
× p  counterexample 13ms

× p: success
  initial balances:
    | Account | Scope | Asset | Color | Balance |
  variables:
    $int0 = 0
  outcome: fails at instruction 2 `$r2 = mk_portion($r0, $r1)`: division by zero
  atoms:

1 counterexample
```

### E. Control flow

#### `jmp_if_true`, `jmp`, labels

```text
if a < 10 then r := a + 10 else r := a - 10
```

$$c = \nu < 10, \qquad R^{\bot}_3 = \neg c, \qquad r_3^{8} = \begin{cases} r_3^{7} = \nu + 10 & \text{if } c \\ r_3^{4} = \nu - 10 & \text{otherwise}\end{cases}$$

**IR** (`branch.ir`)

```ir
  $a = load_var<int>(0)
  $ten = 10
  $small = lt_int($a, $ten)
  jmp_if_true($small, #else)
  $r = $a - $ten
  jmp(#end)
#else
  $r = $a + $ten
#end
  $out = int_copy($r)
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(define-fun $r2@2 () Bool (< |var($int0)| 10))
(define-fun reach@3.f () Bool (not $r2@2))
(define-fun alive@3.f () Bool (not $r2@2))
(define-fun $r3@4 () Int (- |var($int0)| 10))
(define-fun $r3@7 () Int (+ |var($int0)| 10))
(define-fun reach@8 () Bool (or $r2@2 reach@3.f))
(define-fun alive@8 () Bool (or $r2@2 alive@3.f))
(define-fun $r3@8 () Int (ite $r2@2 $r3@7 $r3@4))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
✓ p  valid          14ms

1 valid
```

> **Reading the output.**
>
> The taken edge's guard `reach@3.t` would be just `$r2@2` (true ∧ c = c), which is a leaf, so it has no line. At the label `#end` (index 8) the merge names the new reach and alive and the merged register `$r3@8`. The `jmp(#end)` at 5 emitted nothing: it only parks the state.

#### `jmp_if_false`, and a jump that folds away

`jmp_if_false` jumps on $\neg c$. The second jump's condition is $0 < 5 \to \text{true}$, so `jmp_if_false` never jumps. No clone is made, `#never` has only the fall-through edge, and no merge lines are emitted.

$$r_0^{5} = \begin{cases} -\nu & \text{if } \nu < 0 \text{ (fell through)}\\ \nu & \text{otherwise (jumped)}\end{cases}\qquad\text{i.e. } |\nu|$$

**IR** (`branch_false.ir`)

```ir
  $a = load_var<int>(0)
  $zero = 0
  $neg = lt_int($a, $zero)
  jmp_if_false($neg, #end)
  $a = neg_int($a)
#end
  $five = 5
  $big = lt_int($zero, $five)
  jmp_if_false($big, #never)
  $x = $a + $five
#never
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
(declare-const |var($int0)| Int)
(define-fun $r2@2 () Bool (< |var($int0)| 0))
(define-fun reach@3.t () Bool (not $r2@2))
(define-fun alive@3.t () Bool (not $r2@2))
(define-fun $r0@4 () Int (- |var($int0)|))
(define-fun reach@5 () Bool (or $r2@2 reach@3.t))
(define-fun alive@5 () Bool (or $r2@2 alive@3.t))
(define-fun $r0@5 () Int (ite $r2@2 $r0@4 |var($int0)|))
(define-fun $r5@9 () Int (+ $r0@5 5))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
✓ p  valid          15ms

1 valid
```

### F. Funds

All funds instructions work on the **current asset** (`set_current_asset`). It must be a constant. If funds are still queued when it changes, the run fails (§ queued).

#### `pull_account(account, cap, overdraft: 0)`: an ordinary source

The general rule (`encode/funds.go`), with $b$ the running balance:

$$\text{av} = \mathrm{max}_0\!\big(b + \mathrm{max}_0(\textit{overdraft})\big), \qquad \textit{pulled} = \begin{cases}\mathrm{max}_0(\textit{cap}) & \text{if } \textit{cap} < \text{av}\\ \text{av} & \text{otherwise}\end{cases}, \qquad b' = b - \textit{pulled}$$

The pulled amount is pushed on the **queue** as a slot. Then `send_to_account` with no cap empties every slot into the destination:

$$\textit{recv}_{dest} \mathrel{+}= \textit{pulled},\quad \textit{sent}_{src} \mathrel{+}= \textit{pulled},\quad \textit{moved}_{src\to dest} \mathrel{+}= \textit{pulled},\quad b_{dest} \mathrel{+}= \textit{pulled}$$

**IR** (`pull_cap_od.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $src = "src"
  $cap = 100
  $zero = 0
  $pulled = pull_account(account: $src, cap: $cap, overdraft: $zero)
  $dest = "dest"
  send_to_account(account: $dest)
```

**Property**

```text
prop p: success => received(@dest, USD/2) <= 100
```

**Emitted SMT**

```smt
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@src,USD/2)| Int)
; 5: $r4 = pull_account(account: $r1, cap: $r2, overdraft: $r3)
(define-fun available@5 () Int (ite (< |before(@src,USD/2)| 0) 0 |before(@src,USD/2)|))
(define-fun $r4@5 () Int (ite (< 100 available@5) 100 available@5))
(define-fun |bal(@src,USD/2)@5| () Int (- |before(@src,USD/2)| $r4@5))
; 7: send_to_account(account: $r5)
(define-fun |bal(@dest,USD/2)@7| () Int (+ |before(@dest,USD/2)| $r4@5))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 $r4@5))
(define-fun |sent(@src,USD/2)| () Int (ite fails 0 $r4@5))
(define-fun |received(@src,USD/2)| () Int 0)
(define-fun |moved(@src,@dest,USD/2)| () Int (ite fails 0 $r4@5))

; property p: success => received(@dest, USD/2) <= 100
(define-fun property () Bool (=> success (<= |received(@dest,USD/2)| 100)))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          33ms

1 valid
```

> **Reading the output.**
>
> With `overdraft: 0` and `cap: 100` constant, $\mathrm{max}_0(0) = 0$ and $\mathrm{max}_0(100) = 100$ folded away: $\text{av} = \mathrm{max}_0(\beta)$ and $\textit{pulled} = \min(100, \text{av})$. The running totals `sent`, `received`, `moved` at 7 were leaves ($0 + \textit{pulled}$), so they have no line. They show up directly in the outputs.

#### `pull_account(account, overdraft)`: bounded overdraft, no cap

$$\text{av} = \mathrm{max}_0(\beta + 20), \qquad \textit{pulled} = \text{av}$$

**IR** (`pull_od.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $src = "src"
  $od = 20
  $pulled = pull_account(account: $src, overdraft: $od)
  $dest = "dest"
  send_to_account(account: $dest)
```

**Property**

```text
prop p: after(@src, USD/2) >= -20
```

**Emitted SMT**

```smt
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@src,USD/2)| Int)
; 4: $r3 = pull_account(account: $r1, overdraft: $r2)
(define-fun available@4 () Int (ite (< (+ |before(@src,USD/2)| 20) 0) 0 (+ |before(@src,USD/2)| 20)))
(define-fun |bal(@src,USD/2)@4| () Int (- |before(@src,USD/2)| available@4))
; 6: send_to_account(account: $r4)
(define-fun |bal(@dest,USD/2)@6| () Int (+ |before(@dest,USD/2)| available@4))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 available@4))
(define-fun |sent(@src,USD/2)| () Int (ite fails 0 available@4))
(define-fun |received(@src,USD/2)| () Int 0)
(define-fun |moved(@src,@dest,USD/2)| () Int (ite fails 0 available@4))

; property p: after(@src, USD/2) >= -20
(define-fun property () Bool (<= (- 20) |after(@src,USD/2)|))
(assert (not property))
```

**Verdict**

```text
× p  counterexample 16ms

× p: after(@src, USD/2) >= -20
  initial balances:
    | Account | Asset | Balance |
    | dest    | USD/2 | 0       |
    | src     | USD/2 | -21     |
  outcome: success
  atoms:
    after(@src, USD/2) = -21

1 counterexample
```

> **Watch out.**
>
> ⚠ The counterexample shows that the overdraft bounds what one pull can take, not the balance. Starting from $\beta = -21$, nothing is pulled and $\textit{after} = -21 < -20$. Negative initial balances are part of the universe being checked.

#### `pull_account(account, cap)`: unbounded source (`@world`)

No overdraft operand means the overdraft is unbounded, and the balance is **never read**:

$$\textit{pulled} = \mathrm{max}_0(\textit{cap}), \qquad b'_{world} = \beta_{world} - \textit{pulled}$$

**IR** (`pull_world.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $world = "world"
  $cap = load_var<int>(0)
  $pulled = pull_account(account: $world, cap: $cap)
  $dest = "dest"
  send_to_account(account: $dest)
```

**Property**

```text
prop p: received(@dest, USD/2) >= 0
```

**Emitted SMT**

```smt
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@world,USD/2)| Int)
(declare-const |var($int0)| Int)
; 4: $r3 = pull_account(account: $r1, cap: $r2)
(define-fun $r3@4 () Int (ite (< |var($int0)| 0) 0 |var($int0)|))
(define-fun |bal(@world,USD/2)@4| () Int (- |before(@world,USD/2)| $r3@4))
; 6: send_to_account(account: $r4)
(define-fun |bal(@dest,USD/2)@6| () Int (+ |before(@dest,USD/2)| $r3@4))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 $r3@4))
(define-fun |sent(@world,USD/2)| () Int (ite fails 0 $r3@4))
(define-fun |received(@world,USD/2)| () Int 0)
(define-fun |moved(@world,@dest,USD/2)| () Int (ite fails 0 $r3@4))

; property p: received(@dest, USD/2) >= 0
(define-fun property () Bool (<= 0 |received(@dest,USD/2)|))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          14ms

1 valid
```

#### `pull_account(account)`: neither cap nor overdraft

This would pull an infinite amount, so the VM rejects it. The model has a certain failure, `fail@3 = true` (*uncapped source*), and the path is dead: the following `send_to_account` is not encoded at all.

**IR** (`pull_uncapped.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $world = "world"
  $pulled = pull_account(account: $world)
  $dest = "dest"
  send_to_account(account: $dest)
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@world,USD/2)| Int)
; 3: $r2 = pull_account(account: $r1)
(define-fun fail@3 () Bool true)

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@3)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int 0)
(define-fun |sent(@world,USD/2)| () Int 0)
(define-fun |received(@world,USD/2)| () Int 0)

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
× p  counterexample 14ms

× p: success
  initial balances:
    | Account | Asset | Balance |
    | dest    | USD/2 | 0       |
    | world   | USD/2 | 0       |
  outcome: fails at instruction 3 `$r2 = pull_account(account: $r1)`: uncapped source
  atoms:

1 counterexample
```

#### `send_to_account(account, cap)`: a capped send draws from the queue in pull order

For each slot $q_s$ in pull order, with remaining cap $\rho$ (initially the cap):

$$t_s = \begin{cases}\min(q_s, \rho) & \rho > 0\\ 0 & \text{otherwise}\end{cases},\qquad \rho \leftarrow \rho - t_s, \qquad q_s \leftarrow q_s - t_s$$

$$\textit{recv}_{dest} \mathrel{+}= \textstyle\sum_s t_s,\quad \textit{sent}_{a_s} \mathrel{+}= t_s,\quad \textit{moved}_{a_s \to dest} \mathrel{+}= t_s$$

Here 40 from `@a` and 40 from `@b` are queued. Then 50 go to `@dest` and the rest to `@rest`:

**IR** (`send_capped.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $zero = 0
  $a = "a"
  $b = "b"
  $forty = 40
  $p1 = pull_account(account: $a, cap: $forty, overdraft: $zero)
  $p2 = pull_account(account: $b, cap: $forty, overdraft: $zero)
  $dest = "dest"
  $fifty = 50
  send_to_account(account: $dest, cap: $fifty)
  $rest = "rest"
  send_to_account(account: $rest)
```

**Property**

```text
prop p: success => received(@dest, USD/2) <= 50
```

**Emitted SMT**

```smt
(declare-const |before(@a,USD/2)| Int)
(declare-const |before(@b,USD/2)| Int)
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@rest,USD/2)| Int)
; 6: $r5 = pull_account(account: $r2, cap: $r4, overdraft: $r1)
(define-fun available@6 () Int (ite (< |before(@a,USD/2)| 0) 0 |before(@a,USD/2)|))
(define-fun $r5@6 () Int (ite (< 40 available@6) 40 available@6))
(define-fun |bal(@a,USD/2)@6| () Int (- |before(@a,USD/2)| $r5@6))
; 7: $r6 = pull_account(account: $r3, cap: $r4, overdraft: $r1)
(define-fun available@7 () Int (ite (< |before(@b,USD/2)| 0) 0 |before(@b,USD/2)|))
(define-fun $r6@7 () Int (ite (< 40 available@7) 40 available@7))
(define-fun |bal(@b,USD/2)@7| () Int (- |before(@b,USD/2)| $r6@7))
; 10: send_to_account(account: $r7, cap: $r8)
(define-fun |take#6@10| () Int (ite (< $r5@6 50) $r5@6 50))
(define-fun |rem#6@10| () Int (- 50 |take#6@10|))
(define-fun |slot#6@10| () Int (- $r5@6 |take#6@10|))
(define-fun |take#7@10| () Int (ite (< 0 |rem#6@10|) (ite (< $r6@7 |rem#6@10|) $r6@7 |rem#6@10|) 0))
(define-fun |rem#7@10| () Int (- |rem#6@10| |take#7@10|))
(define-fun |slot#7@10| () Int (- $r6@7 |take#7@10|))
(define-fun |received(@dest,USD/2)@10| () Int (+ |take#6@10| |take#7@10|))
(define-fun |bal(@dest,USD/2)@10| () Int (+ |before(@dest,USD/2)| (+ |take#6@10| |take#7@10|)))
; 12: send_to_account(account: $r9)
(define-fun |sent(@a,USD/2)@12| () Int (+ |take#6@10| |slot#6@10|))
(define-fun |sent(@b,USD/2)@12| () Int (+ |take#7@10| |slot#7@10|))
(define-fun |received(@rest,USD/2)@12| () Int (+ |slot#6@10| |slot#7@10|))
(define-fun |bal(@rest,USD/2)@12| () Int (+ |before(@rest,USD/2)| (+ |slot#6@10| |slot#7@10|)))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@a,USD/2)| () Int (ite fails 0 |sent(@a,USD/2)@12|))
(define-fun |received(@a,USD/2)| () Int 0)
(define-fun |sent(@b,USD/2)| () Int (ite fails 0 |sent(@b,USD/2)@12|))
(define-fun |received(@b,USD/2)| () Int 0)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 |received(@dest,USD/2)@10|))
(define-fun |sent(@rest,USD/2)| () Int 0)
(define-fun |received(@rest,USD/2)| () Int (ite fails 0 |received(@rest,USD/2)@12|))
(define-fun |moved(@a,@dest,USD/2)| () Int (ite fails 0 |take#6@10|))
(define-fun |moved(@a,@rest,USD/2)| () Int (ite fails 0 |slot#6@10|))
(define-fun |moved(@b,@dest,USD/2)| () Int (ite fails 0 |take#7@10|))
(define-fun |moved(@b,@rest,USD/2)| () Int (ite fails 0 |slot#7@10|))

; property p: success => received(@dest, USD/2) <= 50
(define-fun property () Bool (=> success (<= |received(@dest,USD/2)| 50)))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          40ms

1 valid
```

> **Reading the output.**
>
> For the first slot, $\rho = 50 > 0$ folded, so `take#6@10` is a plain `min`. The second slot keeps the full `ite (< 0 rem) …` form. The uncapped send at 12 takes what is left in each slot, `slot#6@10` and `slot#7@10`. So $\textit{sent}_a = t_6 + q_6$, which is the whole pull.

#### `send_to_account()` with no account: `kept`, a refund

With no destination, the remaining slots are returned to their source balances. There are no postings and no totals:

$$b_{src} \mathrel{+}= q_s,\qquad \textit{sent}, \textit{recv}, \textit{moved} \text{ unchanged}$$

**IR** (`send_kept.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $zero = 0
  $src = "src"
  $cap = 100
  $p = pull_account(account: $src, cap: $cap, overdraft: $zero)
  $dest = "dest"
  $half = 50
  send_to_account(account: $dest, cap: $half)
  send_to_account()
```

**Property**

```text
prop p: success => sent(@src, USD/2) <= 50
```

**Emitted SMT**

```smt
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@src,USD/2)| Int)
; 5: $r4 = pull_account(account: $r2, cap: $r3, overdraft: $r1)
(define-fun available@5 () Int (ite (< |before(@src,USD/2)| 0) 0 |before(@src,USD/2)|))
(define-fun $r4@5 () Int (ite (< 100 available@5) 100 available@5))
(define-fun |bal(@src,USD/2)@5| () Int (- |before(@src,USD/2)| $r4@5))
; 8: send_to_account(account: $r5, cap: $r6)
(define-fun |take#5@8| () Int (ite (< $r4@5 50) $r4@5 50))
(define-fun |rem#5@8| () Int (- 50 |take#5@8|))
(define-fun |slot#5@8| () Int (- $r4@5 |take#5@8|))
(define-fun |bal(@dest,USD/2)@8| () Int (+ |before(@dest,USD/2)| |take#5@8|))
; 9: send_to_account()
(define-fun |bal(@src,USD/2)@9| () Int (+ |bal(@src,USD/2)@5| |slot#5@8|))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 |take#5@8|))
(define-fun |sent(@src,USD/2)| () Int (ite fails 0 |take#5@8|))
(define-fun |received(@src,USD/2)| () Int 0)
(define-fun |moved(@src,@dest,USD/2)| () Int (ite fails 0 |take#5@8|))

; property p: success => sent(@src, USD/2) <= 50
(define-fun property () Bool (=> success (<= |sent(@src,USD/2)| 50)))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          33ms

1 valid
```

#### Funds left in the queue: fail at the end (or at `set_current_asset`)

The VM *fails closed* if a pull is never sent. At the end of the run (pseudo-index = number of instructions, here 6) and at every `set_current_asset`:

$$F_{\text{end}} = A \wedge \bigvee_s (q_s > 0)$$

**IR** (`queued.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $zero = 0
  $src = "src"
  $cap = 100
  $p = pull_account(account: $src, cap: $cap, overdraft: $zero)
```

**Property**

```text
prop p: success => before(@src, USD/2) <= 0
```

**Emitted SMT**

```smt
(declare-const |before(@src,USD/2)| Int)
; 5: $r4 = pull_account(account: $r2, cap: $r3, overdraft: $r1)
(define-fun available@5 () Int (ite (< |before(@src,USD/2)| 0) 0 |before(@src,USD/2)|))
(define-fun $r4@5 () Int (ite (< 100 available@5) 100 available@5))
(define-fun |bal(@src,USD/2)@5| () Int (- |before(@src,USD/2)| $r4@5))
(define-fun fail@6 () Bool (< 0 $r4@5))
(define-fun alive@6 () Bool (not (< 0 $r4@5)))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@6)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@src,USD/2)| () Int 0)
(define-fun |received(@src,USD/2)| () Int 0)

; property p: success => before(@src, USD/2) <= 0
(define-fun property () Bool (=> success (<= |before(@src,USD/2)| 0)))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          36ms

1 valid
```

For a compiled script the slots are all drained by an uncapped send, so $q_s$ folds to 0 and this failure disappears.

#### `save(account, asset, amount)` and `save(account, asset)`

`save` reserves funds. It lowers the running balance that later pulls and `balance()` see. It is **not** a posting and never touches `sent`/`received`/`after`.

$$b' = \begin{cases} b & \text{if } b \le 0 \quad(\text{saving never forgives a debt})\\ \mathrm{max}_0(b - \textit{amount}) & \text{otherwise}\end{cases} \qquad\qquad b' = \min(b, 0)\ \ \text{(save all)}$$

**IR** (`save.ir`)

```ir
  $asset = "USD/2"
  $src = "src"
  $fifty = 50
  save(account: $src, asset: $asset, amount: $fifty)
  $other = "other"
  save(account: $other, asset: $asset)
  set_current_asset($asset)
  $zero = 0
  $cap = 100
  $p = pull_account(account: $src, cap: $cap, overdraft: $zero)
  $dest = "dest"
  send_to_account(account: $dest)
```

**Property**

```text
prop p: success => received(@dest, USD/2) <= before(@src, USD/2) - 50
```

**Emitted SMT**

```smt
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@other,USD/2)| Int)
(declare-const |before(@src,USD/2)| Int)
; 3: save(account: $r1, asset: $r0, amount: $r2)
(define-fun |bal(@src,USD/2)@3| () Int (ite (<= |before(@src,USD/2)| 0) |before(@src,USD/2)| (ite (< (- |before(@src,USD/2)| 50) 0) 0 (- |before(@src,USD/2)| 50))))
; 5: save(account: $r3, asset: $r0)
(define-fun |bal(@other,USD/2)@5| () Int (ite (< |before(@other,USD/2)| 0) |before(@other,USD/2)| 0))
; 9: $r6 = pull_account(account: $r1, cap: $r5, overdraft: $r4)
(define-fun available@9 () Int (ite (< |bal(@src,USD/2)@3| 0) 0 |bal(@src,USD/2)@3|))
(define-fun $r6@9 () Int (ite (< 100 available@9) 100 available@9))
(define-fun |bal(@src,USD/2)@9| () Int (- |bal(@src,USD/2)@3| $r6@9))
; 11: send_to_account(account: $r7)
(define-fun |bal(@dest,USD/2)@11| () Int (+ |before(@dest,USD/2)| $r6@9))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 $r6@9))
(define-fun |sent(@other,USD/2)| () Int 0)
(define-fun |received(@other,USD/2)| () Int 0)
(define-fun |sent(@src,USD/2)| () Int (ite fails 0 $r6@9))
(define-fun |received(@src,USD/2)| () Int 0)
(define-fun |moved(@src,@dest,USD/2)| () Int (ite fails 0 $r6@9))

; property p: success => received(@dest, USD/2) <= before(@src, USD/2) - 50
(define-fun property () Bool (=> success (<= |received(@dest,USD/2)| (- |before(@src,USD/2)| 50))))
(assert (not property))
```

**Verdict**

```text
× p  counterexample 18ms

× p: success => received(@dest, USD/2) <= before(@src, USD/2) - 50
  initial balances:
    | Account | Asset | Balance |
    | dest    | USD/2 | 0       |
    | other   | USD/2 | 0       |
    | src     | USD/2 | 0       |
  outcome: success
  atoms:
    before(@src, USD/2) = 0
    received(@dest, USD/2) = 0

1 counterexample
```

> **Reading the output.**
>
> The pull at 9 reads `|bal(@src,USD/2)@3|`, the balance after the save, not $\beta_{src}$. The counterexample is instructive: with $\beta = 0$ nothing is pulled, and $0 \le 0 - 50$ is false. The property needed `before(@src, USD/2) >= 50 =>` in front.

#### `balance(account, asset)` and `assert_non_negative_balance`

$$r := b_{a}\ (\text{the running balance}),\qquad F = A \wedge (r < 0)$$

**IR** (`balance.ir`)

```ir
  $asset = "USD/2"
  $src = "src"
  $bal = balance($src, $asset)
  assert_non_negative_balance($bal, $src)
  set_current_asset($asset)
  $zero = 0
  $p = pull_account(account: $src, cap: $bal, overdraft: $zero)
  $dest = "dest"
  send_to_account(account: $dest)
```

**Property**

```text
prop p: success => after(@src, USD/2) == 0
```

**Emitted SMT**

```smt
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@src,USD/2)| Int)
(define-fun fail@3 () Bool (< |before(@src,USD/2)| 0))
(define-fun alive@3 () Bool (not (< |before(@src,USD/2)| 0)))
; 6: $r4 = pull_account(account: $r1, cap: $r2, overdraft: $r3)
(define-fun available@6 () Int (ite (< |before(@src,USD/2)| 0) 0 |before(@src,USD/2)|))
(define-fun $r4@6 () Int (ite (< |before(@src,USD/2)| available@6) (ite (< |before(@src,USD/2)| 0) 0 |before(@src,USD/2)|) available@6))
(define-fun |bal(@src,USD/2)@6| () Int (- |before(@src,USD/2)| $r4@6))
; 8: send_to_account(account: $r5)
(define-fun |bal(@dest,USD/2)@8| () Int (+ |before(@dest,USD/2)| $r4@6))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@3)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 $r4@6))
(define-fun |sent(@src,USD/2)| () Int (ite fails 0 $r4@6))
(define-fun |received(@src,USD/2)| () Int 0)
(define-fun |moved(@src,@dest,USD/2)| () Int (ite fails 0 $r4@6))

; property p: success => after(@src, USD/2) == 0
(define-fun property () Bool (=> success (= |after(@src,USD/2)| 0)))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          31ms

1 valid
```

The balance was still $\beta_{src}$, a leaf, so `balance` emitted nothing. The register is simply `|before(@src,USD/2)|`, visible in `$r4@6` where it is used as the cap.

#### `assert_non_negative_amount`, `check_enough_funds`

$$F_3 = \nu < 0, \qquad F_7 = A_3 \wedge (\textit{pulled} \ne \nu)$$

**IR** (`checks.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $amt = load_var<int>(0)
  assert_non_negative_amount($amt)
  $src = "src"
  $zero = 0
  $p = pull_account(account: $src, cap: $amt, overdraft: $zero)
  check_enough_funds($p, $amt)
  $dest = "dest"
  send_to_account(account: $dest)
```

**Property**

```text
prop p: success => before(@src, USD/2) >= $int0
```

**Emitted SMT**

```smt
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@src,USD/2)| Int)
(declare-const |var($int0)| Int)
(define-fun fail@3 () Bool (< |var($int0)| 0))
(define-fun alive@3 () Bool (not (< |var($int0)| 0)))
; 6: $r4 = pull_account(account: $r2, cap: $r1, overdraft: $r3)
(define-fun available@6 () Int (ite (< |before(@src,USD/2)| 0) 0 |before(@src,USD/2)|))
(define-fun $r4@6 () Int (ite (< |var($int0)| available@6) (ite (< |var($int0)| 0) 0 |var($int0)|) available@6))
(define-fun |bal(@src,USD/2)@6| () Int (- |before(@src,USD/2)| $r4@6))
(define-fun fail@7 () Bool (and alive@3 (not (= $r4@6 |var($int0)|))))
(define-fun alive@7 () Bool (and alive@3 (= $r4@6 |var($int0)|)))
; 9: send_to_account(account: $r5)
(define-fun |bal(@dest,USD/2)@9| () Int (+ |before(@dest,USD/2)| $r4@6))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool (or fail@3 fail@7))
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 $r4@6))
(define-fun |sent(@src,USD/2)| () Int (ite fails 0 $r4@6))
(define-fun |received(@src,USD/2)| () Int 0)
(define-fun |moved(@src,@dest,USD/2)| () Int (ite fails 0 $r4@6))

; property p: success => before(@src, USD/2) >= $int0
(define-fun property () Bool (=> success (<= |var($int0)| |before(@src,USD/2)|)))
(assert (not property))
```

**Verdict**

```text
× p  counterexample 21ms

× p: success => before(@src, USD/2) >= $int0
  initial balances:
    | Account | Asset | Balance |
    | dest    | USD/2 | 0       |
    | src     | USD/2 | -1      |
  variables:
    $int0 = 0
  outcome: success
  atoms:
    $int0 = 0
    before(@src, USD/2) = -1

1 counterexample
```

> **Watch out.**
>
> ⚠ The counterexample $\nu = 0$, $\beta_{src} = -1$: sending 0 succeeds even from a negative balance, and $-1 \ge 0$ is false. This is a typical "the property was too strong" finding.

#### `assert_same_asset`

Both operands must be constant strings. If they are equal, nothing is emitted. If they differ, the failure is certain (`fail@4 = true`):

**IR** (`same_asset.ir`)

```ir
  $usd = "USD/2"
  $usd2 = "USD/2"
  assert_same_asset($usd, $usd2)
  $eur = "EUR/2"
  assert_same_asset($usd, $eur)
```

**Property**

```text
prop p: fails
```

**Emitted SMT**

```smt
(define-fun fail@4 () Bool true)

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@4)
(define-fun success () Bool (not fails))

; property p: fails
(define-fun property () Bool (not success))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          16ms

1 valid
```

#### `set_current_asset`

This emits nothing by itself. It records the asset in the state, which then appears in every symbol name (`USD/2`), and it checks the queue (see above).

### G. Account and string variables

#### `load_var<str>` and `assert_valid_account`

`$str0` gets 3 candidates: index 0 is `world`, 1 is `fresh0` (any account nobody names) and 2 is `""` (any invalid name).

$$F_6 = (\nu = 2) \quad(\text{only the invalid candidate fails}),$$
$$\textit{recv}_{world} \mathrel{+}= (\nu = 0)\ ?\ 100 : 0,\qquad \textit{recv}_{fresh0} \mathrel{+}= (\nu = 1)\ ?\ 100 : 0$$

**IR** (`strvar.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $cap = 100
  $world = "world"
  $pulled = pull_account(account: $world, cap: $cap)
  $dest = load_var<str>(0)
  assert_valid_account($dest)
  send_to_account(account: $dest)
```

**Property**

```text
prop p: success => received(@world, USD/2) == 0
```

**Emitted SMT**

```smt
(declare-const |before(@fresh0,USD/2)| Int)
(declare-const |before(@world,USD/2)| Int)
(declare-const |var($str0)| Int) ; $str0 is one of 3 candidates
(assert (and (<= 0 |var($str0)|) (< |var($str0)| 3)))
; 4: $r3 = pull_account(account: $r2, cap: $r1)
(define-fun |bal(@world,USD/2)@4| () Int (- |before(@world,USD/2)| 100))
(define-fun fail@6 () Bool (= |var($str0)| 2))
(define-fun alive@6 () Bool (not (= |var($str0)| 2)))
; 7: send_to_account(account: $r4)
(define-fun |moved(@world,@fresh0,USD/2)@7| () Int (ite (= |var($str0)| 1) 100 0))
(define-fun |moved(@world,@world,USD/2)@7| () Int (ite (= |var($str0)| 0) 100 0))
(define-fun |received(@world,USD/2)@7| () Int (ite (= |var($str0)| 0) 100 0))
(define-fun |bal(@world,USD/2)@7| () Int (+ |bal(@world,USD/2)@4| (ite (= |var($str0)| 0) 100 0)))
(define-fun |received(@fresh0,USD/2)@7| () Int (ite (= |var($str0)| 1) 100 0))
(define-fun |bal(@fresh0,USD/2)@7| () Int (+ |before(@fresh0,USD/2)| (ite (= |var($str0)| 1) 100 0)))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@6)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@fresh0,USD/2)| () Int 0)
(define-fun |received(@fresh0,USD/2)| () Int (ite fails 0 |received(@fresh0,USD/2)@7|))
(define-fun |sent(@world,USD/2)| () Int (ite fails 0 100))
(define-fun |received(@world,USD/2)| () Int (ite fails 0 |received(@world,USD/2)@7|))
(define-fun |moved(@world,@fresh0,USD/2)| () Int (ite fails 0 |moved(@world,@fresh0,USD/2)@7|))
(define-fun |moved(@world,@world,USD/2)| () Int (ite fails 0 |moved(@world,@world,USD/2)@7|))

; property p: success => received(@world, USD/2) == 0
(define-fun property () Bool (=> success (= |received(@world,USD/2)| 0)))
(assert (not property))
```

**Verdict**

```text
× p  counterexample 15ms

× p: success => received(@world, USD/2) == 0
  initial balances:
    | Account | Asset | Balance |
    | fresh0  | USD/2 | 0       |
    | world   | USD/2 | 0       |
  variables:
    $str0 = "world"
  outcome: success
  atoms:
    received(@world, USD/2) = 100

1 counterexample
```

> **Reading the output.**
>
> Every effect on the destination is guarded by the choice that makes that candidate the destination. The counterexample `$str0 = "world"` is found by z3 choosing $\nu = 0$: sending from `@world` to `@world` counts as both sent and received.

#### `str_eq` on a variable-built string, and branching on it

`"users:" + $str0` has alternatives `users:vip` ($\nu=0$), `users:fresh0` ($\nu=1$) and `users:` ($\nu=2$, invalid). Comparing with `"users:vip"` gives $(\nu = 0)$. After the branch, the fall-through path has **excluded** candidate 0 (and candidate 2, by `assert_valid_account`), so the pull there only touches `@users:fresh0`:

**IR** (`strvar_eq.ir`)

```ir
  $users = "users:"
  $id = load_var<str>(0)
  $acc = add_string($users, $id)
  assert_valid_account($acc)
  $vip = "users:vip"
  $isvip = str_eq($acc, $vip)
  jmp_if_true($isvip, #end)
  $asset = "USD/2"
  set_current_asset($asset)
  $cap = 10
  $zero = 0
  $p = pull_account(account: $acc, cap: $cap, overdraft: $zero)
  $shop = "shop"
  send_to_account(account: $shop)
#end
```

**Property**

```text
prop p: sent(@users:vip, USD/2) == 0
```

**Emitted SMT**

```smt
(declare-const |before(@shop,USD/2)| Int)
(declare-const |before(@users:fresh0,USD/2)| Int)
(declare-const |before(@users:vip,USD/2)| Int)
(declare-const |var($str0)| Int) ; $str0 is one of 3 candidates
(assert (and (<= 0 |var($str0)|) (< |var($str0)| 3)))
(define-fun fail@3 () Bool (= |var($str0)| 2))
(define-fun alive@3 () Bool (not (= |var($str0)| 2)))
(define-fun reach@6.t () Bool (= |var($str0)| 0))
(define-fun alive@6.t () Bool (and alive@3 (= |var($str0)| 0)))
(define-fun reach@6.f () Bool (not (= |var($str0)| 0)))
(define-fun alive@6.f () Bool (and alive@3 (not (= |var($str0)| 0))))
; 11: $r8 = pull_account(account: $r2, cap: $r6, overdraft: $r7)
(define-fun available@11 () Int (ite (< |before(@users:fresh0,USD/2)| 0) 0 |before(@users:fresh0,USD/2)|))
(define-fun $r8@11 () Int (ite (< 10 available@11) 10 available@11))
(define-fun |bal(@users:fresh0,USD/2)@11| () Int (ite (= |var($str0)| 1) (- |before(@users:fresh0,USD/2)| $r8@11) |before(@users:fresh0,USD/2)|))
; 13: send_to_account(account: $r9)
(define-fun |sent(@users:fresh0,USD/2)@13| () Int (ite (= |var($str0)| 1) $r8@11 0))
(define-fun |moved(@users:fresh0,@shop,USD/2)@13| () Int (ite (= |var($str0)| 1) $r8@11 0))
(define-fun |bal(@shop,USD/2)@13| () Int (+ |before(@shop,USD/2)| $r8@11))
(define-fun reach@14 () Bool (or reach@6.f reach@6.t))
(define-fun alive@14 () Bool (or alive@6.f alive@6.t))
(define-fun $r4@14 () Bool (ite reach@6.f (= |var($str0)| 0) (= |var($str0)| 0)))
(define-fun |bal(@shop,USD/2)@14| () Int (ite reach@6.f |bal(@shop,USD/2)@13| |before(@shop,USD/2)|))
(define-fun |bal(@users:fresh0,USD/2)@14| () Int (ite reach@6.f |bal(@users:fresh0,USD/2)@11| |before(@users:fresh0,USD/2)|))
(define-fun |sent(@users:fresh0,USD/2)@14| () Int (ite reach@6.f |sent(@users:fresh0,USD/2)@13| 0))
(define-fun |received(@shop,USD/2)@14| () Int (ite reach@6.f $r8@11 0))
(define-fun |moved(@users:fresh0,@shop,USD/2)@14| () Int (ite reach@6.f |moved(@users:fresh0,@shop,USD/2)@13| 0))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@3)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@shop,USD/2)| () Int 0)
(define-fun |received(@shop,USD/2)| () Int (ite fails 0 |received(@shop,USD/2)@14|))
(define-fun |sent(@users:fresh0,USD/2)| () Int (ite fails 0 |sent(@users:fresh0,USD/2)@14|))
(define-fun |received(@users:fresh0,USD/2)| () Int 0)
(define-fun |moved(@users:fresh0,@shop,USD/2)| () Int (ite fails 0 |moved(@users:fresh0,@shop,USD/2)@14|))
(define-fun |sent(@users:vip,USD/2)| () Int 0)
(define-fun |received(@users:vip,USD/2)| () Int 0)

; property p: sent(@users:vip, USD/2) == 0
(define-fun property () Bool (= |sent(@users:vip,USD/2)| 0))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          14ms

1 valid
```

### H. Backtracking: `mark_push`, `mark_rewind`, `mark_commit` (`oneof`)

* `mark_push()` opens a region. It emits nothing.
* `mark_rewind()` repays every slot pulled inside the region and zeroes it: $b_a \mathrel{+}= q_s$, $q_s := 0$.
* `mark_commit()` closes the region and keeps what was pulled. It emits nothing.

The program is `oneof { @a @b }` for 100: try `@a`. If it covered 100, jump to the end. Otherwise rewind and take everything from `@b`.

$$b_a^{\#6@10} = b_a^{6} + r_4^{6}\ (\text{repay}),\qquad q_6^{15} = R^{\bot}_9\ ?\ 0 : r_4^{6},\qquad q_{13}^{15} = R^{\bot}_9\ ?\ r_8^{13} : 0$$

**IR** (`marks.ir`)

```ir
  $asset = "USD/2"
  set_current_asset($asset)
  $cap = 100
  $zero = 0
  mark_push()
  $a = "a"
  $pa = pull_account(account: $a, cap: $cap, overdraft: $zero)
  $left = $cap - $pa
  $done = is_zero($left)
  jmp_if_true($done, #end)
  mark_rewind()
  mark_push()
  $b = "b"
  $pb = pull_account(account: $b, cap: $cap, overdraft: $zero)
  check_enough_funds($pb, $cap)
#end
  mark_commit()
  $dest = "dest"
  send_to_account(account: $dest)
```

**Property**

```text
prop p: before(@a, USD/2) == 50 and success => after(@a, USD/2) == 50
```

**Emitted SMT**

```smt
(declare-const |before(@a,USD/2)| Int)
(declare-const |before(@b,USD/2)| Int)
(declare-const |before(@dest,USD/2)| Int)
; 6: $r4 = pull_account(account: $r3, cap: $r1, overdraft: $r2)
(define-fun available@6 () Int (ite (< |before(@a,USD/2)| 0) 0 |before(@a,USD/2)|))
(define-fun $r4@6 () Int (ite (< 100 available@6) 100 available@6))
(define-fun |bal(@a,USD/2)@6| () Int (- |before(@a,USD/2)| $r4@6))
(define-fun $r5@7 () Int (- 100 $r4@6))
(define-fun $r6@8 () Bool (= $r5@7 0))
(define-fun reach@9.f () Bool (not $r6@8))
(define-fun alive@9.f () Bool (not $r6@8))
; 10: mark_rewind()
(define-fun |bal(@a,USD/2)#6@10| () Int (+ |bal(@a,USD/2)@6| $r4@6))
; 13: $r8 = pull_account(account: $r7, cap: $r1, overdraft: $r2)
(define-fun available@13 () Int (ite (< |before(@b,USD/2)| 0) 0 |before(@b,USD/2)|))
(define-fun $r8@13 () Int (ite (< 100 available@13) 100 available@13))
(define-fun |bal(@b,USD/2)@13| () Int (- |before(@b,USD/2)| $r8@13))
(define-fun fail@14 () Bool (and alive@9.f (not (= $r8@13 100))))
(define-fun alive@14 () Bool (and alive@9.f (= $r8@13 100)))
(define-fun reach@15 () Bool (or reach@9.f $r6@8))
(define-fun alive@15 () Bool (or alive@14 $r6@8))
(define-fun |bal(@a,USD/2)@15| () Int (ite reach@9.f |bal(@a,USD/2)#6@10| |bal(@a,USD/2)@6|))
(define-fun |bal(@b,USD/2)@15| () Int (ite reach@9.f |bal(@b,USD/2)@13| |before(@b,USD/2)|))
(define-fun |slot#6@15| () Int (ite reach@9.f 0 $r4@6))
(define-fun |slot#13@15| () Int (ite reach@9.f $r8@13 0))
; 18: send_to_account(account: $r9)
(define-fun |received(@dest,USD/2)@18| () Int (+ |slot#6@15| |slot#13@15|))
(define-fun |bal(@dest,USD/2)@18| () Int (+ |before(@dest,USD/2)| (+ |slot#6@15| |slot#13@15|)))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@14)
(define-fun success () Bool (not fails))
; (after(k) = before + (received - sent) for every k: omitted)
(define-fun |sent(@a,USD/2)| () Int (ite fails 0 |slot#6@15|))
(define-fun |received(@a,USD/2)| () Int 0)
(define-fun |sent(@b,USD/2)| () Int (ite fails 0 |slot#13@15|))
(define-fun |received(@b,USD/2)| () Int 0)
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 |received(@dest,USD/2)@18|))
(define-fun |moved(@a,@dest,USD/2)| () Int (ite fails 0 |slot#6@15|))
(define-fun |moved(@b,@dest,USD/2)| () Int (ite fails 0 |slot#13@15|))

; property p: before(@a, USD/2) == 50 and success => after(@a, USD/2) == 50
(define-fun property () Bool (=> (and (= |before(@a,USD/2)| 50) success) (= |after(@a,USD/2)| 50)))
(assert (not property))
```

**Verdict**

```text
✓ p  valid          35ms

1 valid
```

> **Reading the output.**
>
> The property "if `@a` only has 50 and the run succeeds, `@a` is untouched" is valid. The 50 pulled from `@a` on the losing branch is repaid by `mark_rewind`, and slot 6 is 0 on that path, so the final send moves nothing from `@a`.

### I. Ignored and rejected instructions

#### `set_tx_meta`, `set_account_meta`: ignored

**IR** (`meta.ir`)

```ir
  $k = "key"
  $v = "value"
  set_tx_meta($k, $v)
  $acc = "a"
  set_account_meta($acc, $k, $v)
```

**Property**

```text
prop p: success
```

**Emitted SMT**

```smt
; outputs: the ledger applies nothing on failure
(define-fun fails () Bool false)
(define-fun success () Bool (not fails))

; property p: success
(define-fun property () Bool success)
(assert (not property))
```

**Verdict**

```text
✓ p  valid          15ms

1 valid
```

#### Rejected before encoding

| IR | Message |
| --- | --- |
| `meta<…>`, `meta_monetary` | metadata reads are not supported |
| `assert_valid_color`, `pull_account(…, color: …)` | asset colors are not supported |
| `assert_valid_scope`, `assert_unscoped`, any `scope:` operand | scoped accounts are not supported |
| `mul_portion` of two non-constants, `mk_portion` with a variable denominator | nonlinear portion arithmetic |
| a non-constant asset or account string | the value of string register $rN is not a constant |
| different constant strings or portions joining at a label | … takes different values on joining paths |

## Appendix — a compiled script, end to end

`simple-send.num`:

```text
send [USD/2 100] (
  source = @src
  destination = @dest
)
```

`numscript ir simple-send.num` prints the IR. Instruction indices count labels:

```ir
  $r0 = "world"                                        ; 0
  $r1 = "USD/2"                                        ; 1
  $r2 = 100                                            ; 2
  assert_non_negative_amount($r2)                      ; 3   100 < 0 → false: nothing
  set_current_asset($r1)                               ; 4
  $r3 = 0                                              ; 5
  $r4 = int_copy($r2)                                  ; 6
  $r5 = lt_int($r3, $r2)                               ; 7   0 < 100 → true
  jmp_if_true($r5, #max_end_0)                         ; 8   always taken
  $r4 = int_copy($r3)                                  ; 9   dead
#max_end_0                                             ; 10  one live edge: no merge
  $r6 = "src"                                          ; 11
  $r7 = 0                                              ; 12
  $r8 = str_eq($r6, $r0)                               ; 13  "src" = "world" → false
  jmp_if_false($r8, #not_world_1)                      ; 14  always taken
  $r9 = pull_account(account: $r6, cap: $r4)           ; 15  dead (the @world arm)
  jmp(#pull_end_2)                                     ; 16  dead
#not_world_1                                           ; 17
  $r9 = pull_account(account: $r6, cap: $r4, overdraft: $r7)   ; 18
#pull_end_2                                            ; 19
  check_enough_funds($r9, $r2)                         ; 20
  $r10 = "dest"                                        ; 21
  send_to_account(account: $r10)                       ; 22
```

(The `; n` annotations are added here. The IR format itself has no comments.)

Everything up to index 17 folds away. What remains is the snapshot from `encode/__snapshots__/encode_test.snap`:

```smt
(declare-const |before(@dest,USD/2)| Int)
(declare-const |before(@src,USD/2)| Int)
; 18: $r9 = pull_account(account: $r6, cap: $r4, overdraft: $r7)
(define-fun available@18 () Int (ite (< |before(@src,USD/2)| 0) 0 |before(@src,USD/2)|))
(define-fun $r9@18 () Int (ite (< 10 available@18) 10 available@18))
(define-fun |bal(@src,USD/2)@18| () Int (- |before(@src,USD/2)| $r9@18))
(define-fun fail@20 () Bool (not (= $r9@18 10)))
(define-fun alive@20 () Bool (= $r9@18 10))
; 22: send_to_account(account: $r10)
(define-fun |bal(@dest,USD/2)@22| () Int (+ |before(@dest,USD/2)| $r9@18))

; outputs: the ledger applies nothing on failure
(define-fun fails () Bool fail@20)
(define-fun success () Bool (not fails))
(define-fun |sent(@dest,USD/2)| () Int 0)
(define-fun |received(@dest,USD/2)| () Int (ite fails 0 $r9@18))
(define-fun |sent(@src,USD/2)| () Int (ite fails 0 $r9@18))
(define-fun |received(@src,USD/2)| () Int 0)
(define-fun |moved(@src,@dest,USD/2)| () Int (ite fails 0 $r9@18))
```

(The snapshot uses an amount of 10. The `after` lines are omitted.) In math the whole run is:

$$\text{av} = \mathrm{max}_0(\beta_{src}),\quad p = \min(10, \text{av}),\quad \textit{fails} = (p \ne 10),$$
$$\textit{sent}_{src} = \textit{received}_{dest} = \textit{moved}_{src\to dest} = \textit{fails}\ ?\ 0 : p .$$

From this you can prove by hand what z3 proves: $\textit{success} \iff \beta_{src} \ge 10$, and on success exactly 10 moves.

### Where to look in the code

| Topic | File |
| --- | --- |
| term constructors, folding, `max0`/`min`/`max` | `internal/prove/smt/term.go` |
| printing, quoting `\|…\|` | `internal/prove/smt/print.go` |
| `declare-const`/`define-fun`/`assert`, leaf aliasing | `internal/prove/smt/script.go` |
| solver process, `check-sat`, `get-value`, timeouts | `internal/prove/smt/solver.go` |
| main loop, per-instruction cases, failures, branches, outputs | `internal/prove/encode/encode.go` |
| pull, send, save, balance, rewind | `internal/prove/encode/funds.go` |
| state, merge at labels | `internal/prove/encode/state.go` |
| portions as linear forms | `internal/prove/encode/values.go` |
| guarded strings, `str_eq`, `assert_valid_account` | `internal/prove/encode/strings.go` |
| candidate values of account/string vars | `internal/prove/encode/candidates.go` |
| property → SMT | `internal/prove/prop/lower.go` |
| orchestration, vacuity | `internal/prove/prove.go` |
| induction for systems | `internal/prove/system.go` |

# Guide 2 — Proving properties of many scripts

>
> **What this is.** The first guide explained how *one* run of *one* script becomes an SMT problem. This guide is about **sets of scripts run again and again**: the ledger as a system that evolves over time. It covers:
>
> * the logic you need: first-order logic, theories, Hoare logic;
> * transition systems, invariants and induction, which is what `numscript prove-system` does today;
> * ways to find and check invariants automatically: CHC/Spacer, BMC, k-induction;
> * infinitely many accounts: arrays, quantifiers, symmetry, ghost sums;
> * properties about two runs (commutativity, determinism);
> * modal, dynamic, temporal (LTL/CTL) logic, and what each can express about a ledger.
>
> Every example is input and real output. `numscript prove-system` outputs come from this branch. Examples of techniques that are **not implemented** in numscript are hand-written SMT run on z3 5.5.0, and are marked *(not implemented)*. Any spec syntax proposed for them is marked *(proposed syntax)*.
>

## 0. Is the first guide enough to rewrite the prover?

For the **core**, mostly yes: the first guide covers the SMT language and how each IR instruction is encoded. A rewrite from scratch also needs these, all specified in `prove.md` or in the code:

| Missing piece | Where it is specified | Why you need it |
| --- | --- | --- |
| Exact VM semantics of pulls, sends, overdraft, `kept`, queue, marks | `internal/vm`, and the differential tests in `encode/sweep_test.go`, `funds_ir_test.go` | the model must agree with the VM on every run; the tests are the real specification |
| Property language: grammar, precedence, typechecking, errors | `prove.md` "The property language", `internal/prove/prop` | |
| `forall` expansion and the generic account | `prop/quant.go`, `prove.md` "Quantifiers" | this is the soundness argument for quantifying over accounts |
| Candidate values for `account`/`string` vars and their completeness proof | `encode/candidates.go`, `prove.md` "Account and string vars" | the subtlest correctness argument in the tool |
| Counterexample replay and model-vs-VM comparison | `encode/replay.go`, `prove/prove.go` | turns "sat" into a trustworthy report, and catches prover bugs (`tool-bug`) |
| The compiler lowering from Numscript to IR | `internal/compiler`, `compiler-architecture.md` | to know which IR shapes really occur (`@world` arms, `max(0, ·)` diamonds, allotments) |
| `prove-system`: induction loop and report statuses | `prove/system.go`, `prove.md` "Systems", **this guide** | |
| The logic theory: why induction is sound, what other logics could add | **this guide** | to extend the prover rather than only reimplement it |

> **Key idea.**
>
> **The minimum to rebuild.** You need (1) the encoding from guide 1, (2) the VM semantics, using the differential tests as the oracle, (3) the property language plus `forall` expansion, (4) replay of every counterexample, and (5) the induction loop from §5 of this guide. The rest are extensions.

## Part I — Logic you need

### 1. First-order logic in one sitting

**Terms** denote values: $x$, $3$, $x + y$, $\mathit{bal}(u)$. **Formulas** denote truth:

$$\varphi ::= t_1 < t_2 \mid t_1 = t_2 \mid \neg\varphi \mid \varphi \wedge \varphi \mid \varphi \vee \varphi \mid \varphi \Rightarrow \varphi \mid \forall x.\,\varphi \mid \exists x.\,\varphi$$

* A variable is **bound** if a quantifier introduces it and **free** otherwise. In $\forall u.\ \mathit{bal}(u) \ge n$, $u$ is bound and $n$ is free.
* $\exists x.\,\varphi \equiv \neg\forall x.\,\neg\varphi$. Negation flips quantifiers: $\neg \forall x.\,\varphi \equiv \exists x.\,\neg\varphi$.
* A **model** (an *interpretation*) gives a value to every free symbol. $\mathcal{M} \models \varphi$ means "$\varphi$ is true in $\mathcal{M}$".
* $\varphi$ is **valid**, $\models \varphi$, if it is true in *every* model. It is **satisfiable** if it is true in *some* model.

**What `prove` checks**, with $\vec\beta$ the initial balances, $\vec\nu$ the variables, and $M$ the model formula that *defines* the outputs $\vec o$ (sent, received, …) from them:

$$\models\ \forall \vec\beta\ \forall\vec\nu.\ \big(M(\vec\beta, \vec\nu, \vec o) \Rightarrow \varphi(\vec\beta, \vec\nu, \vec o)\big)$$

The outer $\forall$ is never written in SMT. A formula is satisfiable when *some* assignment of its free symbols makes it true, so

$$\forall \vec x.\ \psi \text{ is valid} \iff \neg\psi \text{ (with } \vec x \text{ free) is unsatisfiable.}$$

The free `declare-const` symbols are the universally quantified variables "in disguise".

> **Watch out.**
>
> **Quantifier alternation is the real limit.** "For every state there is an amount that can be sent" is $\forall\vec\beta\,\exists n.\ \mathit{success}(\vec\beta, n)$. Negated it becomes $\exists \vec\beta\,\forall n.\ \neg\mathit{success}$, and that inner $\forall$ is no longer a free symbol. It needs a quantified solver (§3). Properties with a single kind of quantifier, $\forall$ only, are the easy ones.

**Skolemisation.** An $\exists$ *outside* every $\forall$ can be replaced by a fresh free constant. $\exists \vec\beta.\ \neg\varphi$ is what the solver searches anyway. That is why a counterexample is "just a model".

### 2. Theories: what the symbols mean

SMT is "satisfiability **modulo theories**": some symbols have a fixed meaning.

| Theory | Signature | Decidable? | Used for |
| --- | --- | --- | --- |
| LIA, linear integer arithmetic (Presburger) | $0, 1, +, -, c\cdot x, <, =$ | yes, even *with* quantifiers (Presburger 1929; quantifier elimination, Cooper's algorithm) | amounts and balances: **all of today's prover** |
| NIA, non-linear integer arithmetic | adds $x \cdot y$ | **no** (Hilbert's 10th problem) | what `mul_portion` of two variables would need |
| LRA, linear real arithmetic | over $\mathbb{Q}$ | yes, polynomial for QF | portions *could* be modeled here |
| EUF, uninterpreted functions | $f(x)$ with only $x = y \Rightarrow f(x) = f(y)$ | yes (QF) | abstract "account → something" maps |
| Arrays | $\mathit{select}(a, i)$, $\mathit{store}(a, i, v)$ | yes (QF) | balances over **unboundedly many** accounts (§11) |
| Strings | concatenation, length, regex | QF fragments | account names, if we ever stop enumerating candidates |

The **array axioms** are worth memorising. They say everything about a map that is updated:

$$\mathit{select}(\mathit{store}(a, i, v), i) = v \qquad i \ne j \Rightarrow \mathit{select}(\mathit{store}(a, i, v), j) = \mathit{select}(a, j)$$

### 3. Quantifiers inside SMT

QF problems (`QF_LIA`) are decidable and robust. When a formula has a $\forall$ *inside* it, as in a hypothesis like $\forall u.\ \mathit{bal}(u) \ge 0$, solvers instantiate it:

* **E-matching**: instantiate $\forall u.\,\psi(u)$ with the ground terms $u := t$ that appear in the problem, guided by *triggers* (patterns).
* **MBQI** (model-based quantifier instantiation): build a candidate model, look for a $u$ that violates $\psi$, and add that instance.

Both can loop forever, so `unknown` then means *incomplete*, not only "timeout". That is why the prover expands `forall` itself into a finite conjunction (a named account per instance plus one **generic** account), which keeps it in QF.

### 4. Hoare logic, weakest preconditions, and what the encoder computes

A **Hoare triple** $\{P\}\ S\ \{Q\}$ means: if $P$ holds before $S$, then $Q$ holds after (if $S$ terminates; all scripts do). In relational form, with $T_S(s, s')$ the transition relation of $S$:

$$\{P\}\,S\,\{Q\} \iff \forall s, s'.\ P(s) \wedge T_S(s, s') \Rightarrow Q(s').$$

* The **weakest precondition** $\mathrm{wp}(S, Q)$ is the largest $P$ that works: $\{P\}S\{Q\} \iff P \Rightarrow \mathrm{wp}(S,Q)$.
* The **strongest postcondition** $\mathrm{sp}(S, P)$ is the smallest $Q$ that works: $\exists s.\ P(s) \wedge T_S(s, s')$.

> **Key idea.**
>
> **The encoder computes the transition relation, by symbolic execution.** Its outputs (`after`, `sent`, …) are *terms* over the `before` inputs, so $T_S(\beta, \beta') \equiv \beta' = \mathit{after}(\beta)$, a deterministic function. A `prop` about one script is a triple whose postcondition may also mention the pre-state (a *two-state* predicate): $\{\mathit{true}\}\ S\ \{\varphi(\beta, \mathit{after})\}$.

Example: `send [USD/2 100] (source = @src destination = @dest)`. Its relation, in math:

$$T(\beta, \beta') \equiv \Big(\beta_{src} \ge 100\ \wedge\ \beta'_{src} = \beta_{src} - 100 \wedge \beta'_{dest} = \beta_{dest} + 100\Big) \vee \Big(\beta_{src} < 100 \wedge \beta' = \beta\Big)$$

The weakest precondition for $Q \equiv \beta'_{dest} \ge 100$:

$$\mathrm{wp}(S, Q) = (\beta_{src} \ge 100 \wedge \beta_{dest} + 100 \ge 100) \vee (\beta_{src} < 100 \wedge \beta_{dest} \ge 100) .$$

Computing wp is the "backwards" alternative to the encoder's "forwards" sp. They are dual, and either yields a verification condition for the solver.

## Part II — Many scripts: transition systems

### 5. The ledger as a transition system

A **transition system** is $\mathcal{T} = (S, I, T)$:

* $S$: states. For us a state is a balance map $s : \mathit{Account} \times \mathit{Asset} \to \mathbb{Z}$.
* $I \subseteq S$: initial states. `prove-system` uses one: $I(s) \equiv \forall k.\ s(k) = 0$.
* $T \subseteq S \times S$: transitions. With scripts $S_1, \dots, S_m$, each with variables $\vec\nu_i$:

$$T(s, s') \equiv \bigvee_{i=1}^{m}\ \exists \vec\nu_i.\ T_{S_i}(s, \vec\nu_i, s')$$

The ledger commits a transaction whole or not at all, so a **failed run is a stutter**: $\neg\mathit{success} \Rightarrow s' = s$. The scripts run in any order, any number of times. That nondeterminism is the disjunction $\bigvee_i$ and the $\exists \vec\nu_i$.

**Reachable states** are the least fixpoint:

$$\mathit{Reach} = \mu X.\ I \cup \mathrm{post}(X), \qquad \mathrm{post}(X) = \{ s' \mid \exists s \in X.\ T(s, s')\}$$

or, as a sequence: $\mathit{Reach} = \bigcup_{n\ge 0} \mathrm{post}^n(I)$. Reachability can need **unboundedly many steps**, for example "deposit $n$ times". That is why bounded unrolling (BMC, §9) alone cannot prove safety.

### 6. Invariants and induction

$P$ is an **invariant** if $\mathit{Reach} \subseteq P$: every reachable state satisfies it. Checking this directly needs $\mathit{Reach}$, which is infinite and unknown. The fix is **induction**. $P$ is **inductive** if

$$\underbrace{\forall s.\ I(s) \Rightarrow P(s)}_{\text{base}} \qquad\text{and}\qquad \underbrace{\forall s, s'.\ P(s) \wedge T(s, s') \Rightarrow P(s')}_{\text{step (consecution)}}$$

Then $P \supseteq \mathit{Reach}$, by induction on the number of steps.

> **Key idea.**
>
> Every inductive $P$ is an invariant. **The converse is false.** An invariant can fail the step check from an *unreachable* state that satisfies $P$. Such a state is a **counterexample to induction** (CTI). The fix is to **strengthen** $P$ to an inductive $P \wedge Q$ that rules out the CTI.

How `prove-system` checks a set of invariants $P_1, \dots, P_n$ together. For every script $S_i$ and every $j$, this must be unsatisfiable:

$$M_{S_i}(\beta, \vec\nu, \mathit{after}) \;\wedge\; \bigwedge_{l=1}^{n} P_l[\mathit{bal} := \beta] \;\wedge\; \neg P_j[\mathit{bal} := \mathit{after}]$$

So the set is proved inductive as a whole, $\bigwedge_l P_l$, and each $P_l$ may help prove the others. This is why the report says **conditional** when a member's own checks pass but another member failed: the conjunction is no longer known to be inductive.

A **step property** $\psi(\beta, \mathit{after})$ (`step name: ψ`) is a statement about *transitions*, a "two-state invariant":

$$\forall s, s'.\ \Big(\bigwedge_l P_l(s)\Big) \wedge T(s, s') \Rightarrow \psi(s, s')$$

It is sound for all reachable transitions only when $\bigwedge_l P_l \supseteq \mathit{Reach}$, that is, when every invariant is proved.

### 7. Real runs of `prove-system`

All scripts are `send` transactions over `USD/2`. Below each input you get the exact report, and then how to read it.

#### 7.1 A proved system (`wallet.spec`)

```text
deposit.num:   send [USD/2 100] (source = @world        destination = @users:alice)
transfer.num:  send [USD/2 30]  (source = @users:alice  destination = @users:bob)
fee.num:       send [USD/2 10]  (source = @users:alice  destination = @fees)
withdraw.num:  send [USD/2 50]  (source = @users:bob    destination = @world)
```

```text
// no user ever has a negative balance
inv users_non_negative: forall @u in @users:*: bal(@u, USD/2) >= 0
inv fees_non_negative: bal(@fees, USD/2) >= 0

// @world only issues money. Not inductive on its own (see weak.spec):
// conservation is what rules out a user holding money @world never issued
inv world_only_issues: bal(@world, USD/2) <= 0
inv conservation: bal(@world, USD/2) + bal(@users:alice, USD/2) + bal(@users:bob, USD/2) + bal(@fees, USD/2) == 0

// the fee account never gives money back
step fees_never_decrease: after(@fees, USD/2) >= before(@fees, USD/2)
// a user is never left with a negative balance by a run
step runs_keep_users_non_negative: forall @u in @users:*: success => after(@u, USD/2) >= 0
```

In math:

$$P_1 \equiv \forall u \in \texttt{users:*}.\ \mathit{bal}(u) \ge 0,\quad P_2 \equiv \mathit{bal}(f) \ge 0,\quad P_3 \equiv \mathit{bal}(w) \le 0,\quad P_4 \equiv \mathit{bal}(w) + \mathit{bal}(a) + \mathit{bal}(b) + \mathit{bal}(f) = 0$$

```text
invariants (induction: they hold at zero, and every script preserves all of them together)
  ✓ users_non_negative            proved      zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ fees_non_negative             proved      zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ world_only_issues             proved      zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ conservation                  proved      zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓

step properties (every run of every script, from any state satisfying the invariants)
  ✓ fees_never_decrease           valid       deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ runs_keep_users_non_negative  valid       deposit ✓  transfer ✓  fee ✓  withdraw ✓
```

#### 7.2 Not inductive on its own (`weak.spec`: the same without `conservation`)

```text
invariants (induction: they hold at zero, and every script preserves all of them together)
  ! users_non_negative            conditional zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ! fees_non_negative             conditional zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓
  × world_only_issues             not proved  zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ×
  ! a conditional invariant is preserved only assuming every invariant, including one that is not proved: it is not proved either

step properties (every run of every script, from any state satisfying the invariants)
  ✓ fees_never_decrease           valid       deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ runs_keep_users_non_negative  valid       deposit ✓  transfer ✓  fee ✓  withdraw ✓
  ! some invariant is not proved: a valid step property is only valid from states satisfying the invariants, which may not include every reachable state

× inv world_only_issues: bal(@world, USD/2) <= 0
  is not preserved by withdraw (counterexample)
  state before the run (it satisfies every invariant, but may be unreachable):
    | Account     | Asset | Balance |
    | fees        | USD/2 | 0       |
    | users:*     | USD/2 | 0       |
    | users:alice | USD/2 | 0       |
    | users:bob   | USD/2 | 51      |
    | world       | USD/2 | 0       |
  outcome: success
  balances the invariant reads, before -> after:
    bal(@world, USD/2): 0 -> 50
  either this state is reachable and the script breaks the invariant, or it is not and the invariants are too weak to exclude it: strengthen them
```

> **Reading the output.**
>
> **Reading the CTI.** The state $b = 51,\ w = 0,\ a = f = 0$ satisfies $P_1, P_2, P_3$, but it is unreachable: `@users:bob` holds money `@world` never issued. `withdraw` then pushes `@world` to $+50$. $P_3$ is a true invariant, but it is not *inductive*. Adding $P_4$ (conservation) excludes the CTI, because $0 + 0 + 51 + 0 \ne 0$. With $P_4$ the set is inductive (7.1). Notice the statuses: `world_only_issues` is "not proved" and the others are "conditional".

#### 7.3 A real bug (`wallet.spec` + `advance.num`)

```text
advance.num:  send [USD/2 20] (source = @users:bob allowing overdraft up to [USD/2 20]
                               destination = @users:alice)
```

```text
invariants (induction: they hold at zero, and every script preserves all of them together)
  × users_non_negative            not proved  zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓  advance ×
  ! fees_non_negative             conditional zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓  advance ✓
  ! world_only_issues             conditional zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓  advance ✓
  ! conservation                  conditional zero ✓  deposit ✓  transfer ✓  fee ✓  withdraw ✓  advance ✓
  ! a conditional invariant is preserved only assuming every invariant, including one that is not proved: it is not proved either

step properties (every run of every script, from any state satisfying the invariants)
  ✓ fees_never_decrease           valid       deposit ✓  transfer ✓  fee ✓  withdraw ✓  advance ✓
  × runs_keep_users_non_negative  not valid   deposit ✓  transfer ✓  fee ✓  withdraw ✓  advance ×
  ! some invariant is not proved: a valid step property is only valid from states satisfying the invariants, which may not include every reachable state

× inv users_non_negative: forall @u in @users:*: bal(@u, USD/2) >= 0
  is not preserved by advance (counterexample)
  state before the run (it satisfies every invariant, but may be unreachable):
    | Account     | Asset | Balance |
    | fees        | USD/2 | 0       |
    | users:*     | USD/2 | 0       |
    | users:alice | USD/2 | 0       |
    | users:bob   | USD/2 | 1       |
    | world       | USD/2 | -1      |
  outcome: success
  balances the invariant reads, before -> after:
    bal(@users:*, USD/2): 0 -> 0
    bal(@users:alice, USD/2): 0 -> 20
    bal(@users:bob, USD/2): 1 -> -19
  either this state is reachable and the script breaks the invariant, or it is not and the invariants are too weak to exclude it: strengthen them

× step runs_keep_users_non_negative: forall @u in @users:*: success => after(@u, USD/2) >= 0
  fails for advance (counterexample)
  state before the run (it satisfies every invariant):
    | Account     | Asset | Balance |
    | fees        | USD/2 | 0       |
    | users:*     | USD/2 | 0       |
    | users:alice | USD/2 | 0       |
    | users:bob   | USD/2 | 1       |
    | world       | USD/2 | -1      |
  outcome: success
  atoms:
    after(@users:*, USD/2) = 0
    after(@users:alice, USD/2) = 20
    after(@users:bob, USD/2) = -19
```

> **Watch out.**
>
> z3 returns *some* CTI, not necessarily a reachable one. Here $b = 1$ is unreachable: bob's balance only changes by $+30$ and $-50$, so it is always a multiple of 10. But the bug is real: from the reachable state $b = 0$, `advance` gives $b = -20$. The tool cannot tell the two cases apart by itself. A BMC run (§9) can: it finds the reachable trace in one step.

#### 7.4 Scripts with variables (`vars.spec`, `deposit_n.num` = deposit of any `$n`)

```text
// no user ever has a negative balance
inv users_non_negative: forall @u in @users:*: bal(@u, USD/2) >= 0
inv fees_non_negative: bal(@fees, USD/2) >= 0

// @world only issues money. Not inductive on its own (see weak.spec):
// conservation is what rules out a user holding money @world never issued
inv world_only_issues: bal(@world, USD/2) <= 0
inv conservation: bal(@world, USD/2) + bal(@users:alice, USD/2) + bal(@users:bob, USD/2) + bal(@fees, USD/2) == 0

// the fee account never gives money back
step fees_never_decrease: after(@fees, USD/2) >= before(@fees, USD/2)
// a user is never left with a negative balance by a run
step runs_keep_users_non_negative: forall @u in @users:*: success => after(@u, USD/2) >= 0

// steps scoped to one script may name its variables
// a deposit credits exactly its amount
step deposit_credits on deposit_n: success => delta(@users:alice, USD/2) == $n
// false: a deposit of 0 succeeds
step deposit_positive on deposit_n: success => $n > 0
```

```text
invariants (induction: they hold at zero, and every script preserves all of them together)
  ✓ users_non_negative            proved      zero ✓  deposit_n ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ fees_non_negative             proved      zero ✓  deposit_n ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ world_only_issues             proved      zero ✓  deposit_n ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ conservation                  proved      zero ✓  deposit_n ✓  transfer ✓  fee ✓  withdraw ✓

step properties (every run of every script, from any state satisfying the invariants)
  ✓ fees_never_decrease           valid       deposit_n ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ runs_keep_users_non_negative  valid       deposit_n ✓  transfer ✓  fee ✓  withdraw ✓
  ✓ deposit_credits               valid       deposit_n ✓
  × deposit_positive              not valid   deposit_n ×

× step deposit_positive: success => $n > 0
  fails for deposit_n (counterexample)
  state before the run (it satisfies every invariant):
    | Account     | Asset | Balance |
    | fees        | USD/2 | 0       |
    | users:*     | USD/2 | 0       |
    | users:alice | USD/2 | 0       |
    | users:bob   | USD/2 | 0       |
    | world       | USD/2 | 0       |
  variables:
    $n = 0
  outcome: success
  atoms:
    $n = 0
```

Here `step … on deposit_n` is the triple $\{\bigwedge_l P_l\}\ \texttt{deposit\_n}(\nu_n)\ \{\mathit{success} \Rightarrow \delta_{alice} = \nu_n\}$, checked for all $\nu_n \in \mathbb{Z}$.

#### 7.5 A system over **every** user (`p2p`)

```text
deposit.num:   vars { string $id  number $n }   send [USD/2 $n] (source = @world destination = @users:$id)
transfer.num:  vars { string $from string $to number $n }  ... from @users:$from to @users:$to
withdraw.num:  vars { string $id  number $n }   ... from @users:$id to @world
payout.num:    vars { account $from account $to number $n }  ... from $from to $to
```

```text
// no user ever has a negative balance, whoever the user is
inv users_non_negative: forall @u in @users:*: bal(@u, USD/2) >= 0
inv treasury_non_negative: bal(@treasury, USD/2) >= 0

// a transfer between users creates no money
step transfer_leaves_world on transfer: delta(@world, USD/2) == 0
// a deposit credits the user it names, when the id is one segment
step deposit_credits on deposit: forall @u in @users:*: success => delta(@u, USD/2) >= 0
// only @world pays for a deposit
step deposit_is_paid_by_world on deposit: success => sent(@world, USD/2) == $n
// false: a payout from @world takes from @world
step payout_leaves_world on payout: delta(@world, USD/2) == 0
step payout_leaves_world_otherwise on payout: $from != @world and $to != @world => delta(@world, USD/2) == 0
// false: a payout can drain the treasury
step payout_spares_treasury on payout: delta(@treasury, USD/2) >= 0
```

```text
invariants (induction: they hold at zero, and every script preserves all of them together)
  ✓ users_non_negative             proved      zero ✓  deposit ✓  transfer ✓  withdraw ✓  payout ✓
  ✓ treasury_non_negative          proved      zero ✓  deposit ✓  transfer ✓  withdraw ✓  payout ✓

step properties (every run of every script, from any state satisfying the invariants)
  ✓ transfer_leaves_world          valid       transfer ✓
  ✓ deposit_credits                valid       deposit ✓
  ✓ deposit_is_paid_by_world       valid       deposit ✓
  × payout_leaves_world            not valid   payout ×
  ✓ payout_leaves_world_otherwise  valid       payout ✓
  × payout_spares_treasury         not valid   payout ×

× step payout_leaves_world: delta(@world, USD/2) == 0
  fails for payout (counterexample)
  state before the run (it satisfies every invariant):
    | Account      | Asset | Balance |
    | fresh0       | USD/2 | 0       |
    | fresh1       | USD/2 | 1       |
    | treasury     | USD/2 | 0       |
    | users:*      | USD/2 | 0       |
    | users:fresh0 | USD/2 | 0       |
    | users:fresh1 | USD/2 | 0       |
    | users:fresh2 | USD/2 | 0       |
    | users:fresh3 | USD/2 | 0       |
    | world        | USD/2 | 0       |
  variables:
    $from = @fresh1
    $n = 1
    $to = @world
    (a `fresh` name stands for any name that no script and no property spells out)
  outcome: success
  atoms:
    after(@world, USD/2) = 1
    before(@world, USD/2) = 0

× step payout_spares_treasury: delta(@treasury, USD/2) >= 0
  fails for payout (counterexample)
  state before the run (it satisfies every invariant):
    | Account      | Asset | Balance |
    | fresh0       | USD/2 | 0       |
    | fresh1       | USD/2 | 0       |
    | treasury     | USD/2 | 2       |
    | users:*      | USD/2 | 0       |
    | users:fresh0 | USD/2 | 0       |
    | users:fresh1 | USD/2 | 0       |
    | users:fresh2 | USD/2 | 0       |
    | users:fresh3 | USD/2 | 0       |
    | world        | USD/2 | 0       |
  variables:
    $from = @treasury
    $n = 1
    $to = @world
  outcome: success
  atoms:
    after(@treasury, USD/2) = 1
    before(@treasury, USD/2) = 2
```

$P_1 \equiv \forall u \in \texttt{users:*}.\ \mathit{bal}(u) \ge 0$ is proved for **all** users, including the infinitely many that no script names. They are represented by the generic account `users:*` and the `fresh` candidates. This is a **parametrised** verification result (§11).

#### 7.6 The same with an overdraft for any user (`+ advance.num`)

```text
advance.num:  vars { string $id }
              send [USD/2 20] (source = @users:$id allowing overdraft up to [USD/2 20]
                               destination = @users:$id:card)
```

```text
invariants (induction: they hold at zero, and every script preserves all of them together)
  × users_non_negative             not proved  zero ✓  deposit ✓  transfer ✓  withdraw ✓  payout ✓  advance ×
  ! treasury_non_negative          conditional zero ✓  deposit ✓  transfer ✓  withdraw ✓  payout ✓  advance ✓
  ! a conditional invariant is preserved only assuming every invariant, including one that is not proved: it is not proved either

step properties (every run of every script, from any state satisfying the invariants)
  ✓ transfer_leaves_world          valid       transfer ✓
  ✓ deposit_credits                valid       deposit ✓
  ✓ deposit_is_paid_by_world       valid       deposit ✓
  × payout_leaves_world            not valid   payout ×
  ✓ payout_leaves_world_otherwise  valid       payout ✓
  × payout_spares_treasury         not valid   payout ×
  ! some invariant is not proved: a valid step property is only valid from states satisfying the invariants, which may not include every reachable state

× inv users_non_negative: forall @u in @users:*: bal(@u, USD/2) >= 0
  is not preserved by advance (counterexample)
  state before the run (it satisfies every invariant, but may be unreachable):
    | Account                  | Asset | Balance |
    | treasury                 | USD/2 | 0       |
    | users:*                  | USD/2 | 0       |
    | users:fresh0:card        | USD/2 | 0       |
    | users:fresh0             | USD/2 | 1       |
    | users:fresh1:fresh2:card | USD/2 | 0       |
    | users:fresh1:fresh2      | USD/2 | 0       |
    | users:fresh1             | USD/2 | 0       |
    | users:fresh2             | USD/2 | 0       |
    | users:fresh3             | USD/2 | 0       |
    | world                    | USD/2 | 0       |
  variables:
    $id = "fresh0"
    (a `fresh` name stands for any name that no script and no property spells out)
  outcome: success
  balances the invariant reads, before -> after:
    bal(@users:*, USD/2): 0 -> 0
    bal(@users:fresh0, USD/2): 1 -> -19
    bal(@users:fresh1, USD/2): 0 -> 0
    bal(@users:fresh2, USD/2): 0 -> 0
    bal(@users:fresh3, USD/2): 0 -> 0
  either this state is reachable and the script breaks the invariant, or it is not and the invariants are too weak to exclude it: strengthen them

× step payout_leaves_world: delta(@world, USD/2) == 0
  fails for payout (counterexample)
  state before the run (it satisfies every invariant):
    | Account      | Asset | Balance |
    | fresh0       | USD/2 | 0       |
    | fresh1       | USD/2 | 1       |
    | treasury     | USD/2 | 0       |
    | users:*      | USD/2 | 0       |
    | users:fresh0 | USD/2 | 0       |
    | users:fresh1 | USD/2 | 0       |
    | users:fresh2 | USD/2 | 0       |
    | users:fresh3 | USD/2 | 0       |
    | world        | USD/2 | 0       |
  variables:
    $from = @fresh1
    $n = 1
    $to = @world
    (a `fresh` name stands for any name that no script and no property spells out)
  outcome: success
  atoms:
    after(@world, USD/2) = 1
    before(@world, USD/2) = 0

× step payout_spares_treasury: delta(@treasury, USD/2) >= 0
  fails for payout (counterexample)
  state before the run (it satisfies every invariant):
    | Account      | Asset | Balance |
    | fresh0       | USD/2 | 0       |
    | fresh1       | USD/2 | 0       |
    | treasury     | USD/2 | 2       |
    | users:*      | USD/2 | 0       |
    | users:fresh0 | USD/2 | 0       |
    | users:fresh1 | USD/2 | 0       |
    | users:fresh2 | USD/2 | 0       |
    | users:fresh3 | USD/2 | 0       |
    | world        | USD/2 | 0       |
  variables:
    $from = @treasury
    $n = 1
    $to = @world
  outcome: success
  atoms:
    after(@treasury, USD/2) = 1
    before(@treasury, USD/2) = 2
```

The witness user is `fresh0`, which stands for "any user nobody names". Note also `users:fresh1:fresh2`: an `$id` containing `:` builds an account *outside* the pattern `users:*`, because a `*` matches exactly one segment.

## Part III — Finding and checking invariants automatically

### 8. Constrained Horn Clauses (CHC) and Spacer *(not implemented)*

Today the user writes the invariants. A **CHC solver** *finds* one. You state the system with an **unknown predicate** $\mathit{Inv}$:

$$I(s) \Rightarrow \mathit{Inv}(s) \qquad \mathit{Inv}(s) \wedge T(s,s') \Rightarrow \mathit{Inv}(s') \qquad \mathit{Inv}(s) \wedge \mathit{Bad}(s) \Rightarrow \bot$$

These are *Horn clauses*: each is an implication with at most one unknown predicate in the conclusion. The solver answers:

* **sat**: an interpretation of $\mathit{Inv}$ exists, so the system is **safe**. `get-model` prints the invariant.
* **unsat**: no such $\mathit{Inv}$ exists, so a bad state is **reachable**. The proof is a trace.

z3's CHC engine **Spacer** is an IC3/PDR-style algorithm. It keeps over-approximations $F_0 \subseteq F_1 \subseteq \dots$ of the states reachable in $\le k$ steps and blocks bad states with lemmas obtained by **interpolation** or generalisation, until two frames are equal; that frame is the inductive invariant.

The wallet as CHC, hand-written (literal accounts $w, a, b, f$; a failed run changes nothing, so it adds no clause):

```smt
(set-logic HORN)
(declare-fun Inv (Int Int Int Int) Bool)
(assert (Inv 0 0 0 0))
(assert (forall ((w Int) (a Int) (b Int) (f Int)) (=> (Inv w a b f) (Inv (- w 100) (+ a 100) b f))))
(assert (forall ((w Int) (a Int) (b Int) (f Int)) (=> (and (Inv w a b f) (>= a 30)) (Inv w (- a 30) (+ b 30) f))))
(assert (forall ((w Int) (a Int) (b Int) (f Int)) (=> (and (Inv w a b f) (>= a 10)) (Inv w (- a 10) b (+ f 10)))))
(assert (forall ((w Int) (a Int) (b Int) (f Int)) (=> (and (Inv w a b f) (>= b 50)) (Inv (+ w 50) a (- b 50) f))))
(assert (forall ((w Int) (a Int) (b Int) (f Int)) (=> (and (Inv w a b f) (or (< a 0) (< b 0) (< f 0))) false)))
(check-sat)
(get-model)
```

```text
sat
(
  (define-fun Inv ((x!0 Int) (x!1 Int) (x!2 Int) (x!3 Int)) Bool
    (and (not (<= x!2 (- 1))) (not (<= x!1 (- 1))) (not (<= x!3 (- 1)))))
)
```

Here `x!0..x!3` are $w, a, b, f$. The inferred invariant is $b \ge 0 \wedge a \ge 0 \wedge f \ge 0$ (`not (<= x (- 1))` is $x > -1$). Asking for conservation instead, with query $w + a + b + f \ne 0$:

```text
sat
(
  (define-fun Inv ((x!0 Int) (x!1 Int) (x!2 Int) (x!3 Int)) Bool
    (and (not (<= (+ x!0 x!1 x!2 x!3) (- 1))) (not (>= (+ x!0 x!1 x!2 x!3) 1))))
)
```

$$\mathit{Inv}(w,a,b,f) \equiv w + a + b + f \ge 0 \wedge w + a + b + f \le 0 \;\equiv\; w + a + b + f = 0 .$$

Both answers took under 40 ms. Adding `advance` (bob may go 20 below zero) and asking "can a user be negative?" gives `unsat`: a bad state is reachable.

> **Watch out.**
>
> **Incompleteness, observed.** With the query $w > 0$ alone, Spacer did **not** finish in 60 s (several option sets tried). The invariant it needs, $w \le 0$, follows only from $w = -(a+b+f) \wedge a, b, f \ge 0$, which must be discovered together. Safety of LIA transition systems is undecidable in general, so any invariant finder can diverge. The practical recipe is to **combine** the two: infer simple lemmas (non-negativity, conservation), then check the user's invariants by induction with those lemmas as helpers, as in §6.

For numscript this would mean generating CHC instead of (or next to) the single-step QF problems. The transition relation is already the encoder's output. Only literal accounts fit directly: unbounded users need §11.

### 9. Bounded model checking (BMC) *(not implemented)*

Unroll the system $k$ steps from $I$ and ask whether a bad state can be reached:

$$I(s_0) \wedge \bigwedge_{i<k} T(s_i, s_{i+1}) \wedge \mathit{Bad}(s_k)$$

**sat** gives a concrete **trace** (which script ran at each step). **unsat** only says "not within $k$ steps". The full encoding below is generated by `bmc.py` and run on z3. A selector $\sigma_i \in \{0..m{-}1\}$ picks the script of step $i$:

$$T(s_i, s_{i+1}) \equiv \bigwedge_j \Big(\sigma_i = j \Rightarrow \big(g_j(s_i)\ ?\ s_{i+1} = u_j(s_i) : s_{i+1} = s_i\big)\Big)$$

```smt
(set-logic QF_LIA)
(set-option :produce-models true)
(declare-const w0 Int)
(declare-const a0 Int)
(declare-const b0 Int)
(declare-const f0 Int)
(declare-const w1 Int)
(declare-const a1 Int)
(declare-const b1 Int)
(declare-const f1 Int)
(declare-const s0 Int) ; which script runs at step 0
(assert (and (<= 0 s0) (< s0 5)))
; initial state: every balance is 0
(assert (and (= w0 0) (= a0 0) (= b0 0) (= f0 0)))
; step 0 -> 1
(assert (=> (= s0 0) (ite true (and (= w1 (- w0 100)) (= a1 (+ a0 100)) (= b1 b0) (= f1 f0)) (and (= w1 w0) (= a1 a0) (= b1 b0) (= f1 f0))))) ; deposit
(assert (=> (= s0 1) (ite (>= a0 30) (and (= w1 w0) (= a1 (- a0 30)) (= b1 (+ b0 30)) (= f1 f0)) (and (= w1 w0) (= a1 a0) (= b1 b0) (= f1 f0))))) ; transfer
(assert (=> (= s0 2) (ite (>= a0 10) (and (= w1 w0) (= a1 (- a0 10)) (= b1 b0) (= f1 (+ f0 10))) (and (= w1 w0) (= a1 a0) (= b1 b0) (= f1 f0))))) ; fee
(assert (=> (= s0 3) (ite (>= b0 50) (and (= w1 (+ w0 50)) (= a1 a0) (= b1 (- b0 50)) (= f1 f0)) (and (= w1 w0) (= a1 a0) (= b1 b0) (= f1 f0))))) ; withdraw
(assert (=> (= s0 4) (ite (>= b0 0) (and (= w1 w0) (= a1 (+ a0 20)) (= b1 (- b0 20)) (= f1 f0)) (and (= w1 w0) (= a1 a0) (= b1 b0) (= f1 f0))))) ; advance
; bad state reachable at step 1?
(assert (or (< a1 0) (< b1 0)))
(check-sat)
(get-value (s0 w0 a0 b0 f0 w1 a1 b1 f1))
```

Scripts are indexed `0 deposit, 1 transfer, 2 fee, 3 withdraw, 4 advance`. Query: $a < 0 \vee b < 0$.

```text
k = 1:  sat ((s0 4) (w0 0) (a0 0) (b0 0) (f0 0) (w1 0) (a1 20) (b1 (- 20)) (f1 0))
```

So **one** `advance` from the empty ledger gives bob $-20$. This is the *reachable* counterexample that induction could not tell apart from the unreachable CTI in 7.3.

**Reachability is the dual question.** "Can bob ever hold 50?" is $\mathsf{EF}(b \ge 50)$ (§15) and can be answered by BMC:

```text
k = 2:  unsat
k = 3:  sat ((s0 0) (s1 1) (s2 1) ... (b1 0) (b2 30) (b3 60) ...)      deposit; transfer; transfer
```

### 10. k-induction *(not implemented)*

A stronger induction: assume $P$ on $k$ consecutive states and prove it on the next.

$$\text{base}_k:\ I(s_0) \wedge \bigwedge_{i<k} T(s_i,s_{i+1}) \Rightarrow \bigwedge_{i\le k} P(s_i) \qquad \text{step}_k:\ \bigwedge_{i<k}\big(P(s_i) \wedge T(s_i, s_{i+1})\big) \Rightarrow P(s_k)$$

Real runs of the step check for $P \equiv w \le 0$ on the wallet (no `advance`):

```text
k=1: sat ((s0 3) (w0 0) (a0 0) (b0 50) (f0 0) (w1 50) ...)
k=2: sat ((s0 2) (s1 3) (w0 0) (a0 10) (b0 50) (f0 (- 10)) ... (w2 50) ...)
k=3: sat ((s0 2) (s1 2) (s2 3) (w0 (- 49)) (a0 20) (b0 50) (f0 (- 20)) ... (w3 1) ...)
k=5: sat ((s0 1) (s1 1) (s2 1) (s3 1) (s4 3) (w0 (- 49)) (a0 10) (b0 50) ... (w5 1) ...)
```

> **Watch out.**
>
> **Stuttering defeats k-induction.** In the $k = 5$ trace, steps 0–3 are `transfer` with $a = 10 < 30$: each one *fails* and leaves the state unchanged. Any CTI can be padded with failed runs, so plain k-induction never succeeds here. The standard fix is the **simple-path constraint** $\bigwedge_{i<j} s_i \ne s_j$. Even with it, this $P$ is not $k$-inductive for any $k$, because unreachable states with $w \le 0$ have arbitrarily long histories. Strengthening is needed. With $P \wedge (w{+}a{+}b{+}f = 0) \wedge a,b,f \ge 0$, the $k = 1$ step check is `unsat`.

## Part IV — Infinitely many accounts

### 11. Parametrised systems: arrays, symmetry, ghost sums

`@users:$id` ranges over infinitely many accounts. There are three ways to reason about that.

**(a) Symmetry, what the prover does today.** Accounts that no script or property names are *interchangeable*: any permutation $\pi$ of them maps runs to runs and keeps properties true. So one representative per class is enough: the generic account for `forall`, and `fresh0, fresh1, …` for variables. This is a **small-model property**: if a counterexample exists, one exists over the named accounts plus a few fresh ones. `prove.md` has the bijection argument.

**(b) Arrays and quantifiers.** *(not implemented)* Model the state as an array $\mathit{bal} : \mathit{Account} \to \mathbb{Z}$ and keep $\forall$ in the problem. Below is a transfer between **any** two users, checking that $\forall u.\ \mathit{bal}(u) \ge 0$ is preserved:

```smt
; Unboundedly many accounts: balances as an array Account -> Int.
; transfer(from, to, n) between ANY two users, with the overdraft-0 rule.
(set-logic ALL)
(declare-sort Account 0)
(declare-const world Account)
(declare-fun user (Account) Bool)            ; "matches @users:*"
(declare-const bal (Array Account Int))      ; state before
(declare-const from Account)
(declare-const to Account)
(declare-const n Int)
(assert (user from))
(assert (user to))
(assert (not (user world)))
; hypothesis: forall u. user(u) => bal[u] >= 0
(assert (forall ((u Account)) (=> (user u) (>= (select bal u) 0))))
; the run: succeeds iff n >= 0 and bal[from] >= n; on failure the state is unchanged
(define-fun ok () Bool (and (>= n 0) (>= (select bal from) n)))
(define-fun bal1 () (Array Account Int) (store bal from (- (select bal from) n)))
(define-fun bal2 () (Array Account Int) (store bal1 to (+ (select bal1 to) n)))
(define-fun post () (Array Account Int) (ite ok bal2 bal))
; goal: forall u. user(u) => post[u] >= 0   (negated: some user goes negative)
(declare-const u Account)
(assert (user u))
(assert (< (select post u) 0))
(check-sat)
```

```text
unsat
```

The same with an overdraft of 20:

```text
sat
(((select bal from) 0)
 ((select post u) (- 20))
 ((= u from) true)
 ((= from to) false))
```

$\mathit{bal}(\mathit{from}) = 0$, and after the advance the user $u = \mathit{from}$ holds $-20$. This uses the theory of arrays and one quantified hypothesis. z3 solved both instantly, but in general quantified problems can return `unknown` (§3).

**(c) Sums over a pattern: ghost variables.** *(not implemented)* Conservation over all users, $\sum_{u \in \texttt{users:*}} \mathit{bal}(u)$, is not first-order: no FO formula defines the sum over an unbounded set. The standard trick is a **ghost variable** $G$ that the encoding updates with each run's deltas on matching accounts:

$$G' = G + \sum_{k \text{ touched},\ k \in \texttt{users:*}} (\mathit{after}_k - \beta_k), \qquad \text{invariant: } \mathit{bal}(w) + G + \mathit{bal}(\mathit{fees}) = 0 .$$

Only the finitely many *touched* accounts appear in the update, so it stays QF-LIA. Double-entry gives one sum for free: since $I$ is all zeros and every posting moves value, $\sum_{\text{all } k} \mathit{bal}(k) = 0$ holds in every reachable state of *any* set of scripts.

## Part V — Two runs at once: relational properties

### 12. Hyperproperties, self-composition

Some questions compare **two runs**:

| Property | Formula |
| --- | --- |
| commutativity of $S_1, S_2$ | $\forall s.\ (S_2 \circ S_1)(s) = (S_1 \circ S_2)(s)$ |
| determinism | $\forall s, s_1', s_2'.\ T(s,s_1') \wedge T(s,s_2') \Rightarrow s_1' = s_2'$ (always true for numscript) |
| idempotence | $S \circ S = S$, "running a payout twice changes nothing more" |
| non-interference | "bob's balance cannot influence what alice receives": $s_1 =_{alice} s_2 \Rightarrow S(s_1) =_{alice} S(s_2)$ |

These are **2-safety hyperproperties**: a counterexample is a *pair* of runs. To check one, **self-compose**: put two copies of the encoding (renamed apart) in one problem and assert that the relation fails. *(not implemented)*

Does `transfer;fee` equal `fee;transfer`?

```smt
; Do transfer;fee and fee;transfer end in the same state, from every state?
; Self-composition: two copies of the run, same start.
(set-logic QF_LIA)
(set-option :produce-models true)
(declare-const a Int)   ; bal(@users:alice) before
(declare-const b Int)   ; bal(@users:bob)
(declare-const f Int)   ; bal(@fees)
; order 1: transfer then fee
(define-fun a1 () Int (ite (>= a 30) (- a 30) a))
(define-fun b1 () Int (ite (>= a 30) (+ b 30) b))
(define-fun a12 () Int (ite (>= a1 10) (- a1 10) a1))
(define-fun f12 () Int (ite (>= a1 10) (+ f 10) f))
; order 2: fee then transfer
(define-fun a2 () Int (ite (>= a 10) (- a 10) a))
(define-fun f2 () Int (ite (>= a 10) (+ f 10) f))
(define-fun a21 () Int (ite (>= a2 30) (- a2 30) a2))
(define-fun b21 () Int (ite (>= a2 30) (+ b 30) b))
(assert (not (and (= a12 a21) (= b1 b21) (= f12 f2))))
(check-sat)
(get-value (a a12 b1 f12 a21 b21 f2))
```

```text
sat
((a 39) (a12 9) (b1 0) (f12 0) (a21 29) (b21 (- 30)) (f2 10))
```

From $a = 39$ (and $b = -30$): transfer-then-fee gives alice 9 and fees 0, because the fee fails at $9 < 10$. Fee-then-transfer gives alice 29, because the transfer fails at $29 < 30$. **Order matters.** With the precondition $a \ge 40$ the same problem is `unsat`, so the two commute whenever alice can pay both.

> **Reading the output.**
>
> A proposed spec form *(proposed syntax)*: `commute transfer, fee: before(@users:alice, USD/2) >= 40`. It would compile to exactly this self-composed problem.

## Part VI — Modal, dynamic and temporal logic

### 13. Modal logic: necessity and possibility

A **Kripke structure** is $\mathcal{K} = (W, R, V)$: worlds $W$, an accessibility relation $R \subseteq W\times W$, and a valuation $V$ saying which atomic facts hold in each world. Modal logic adds two operators:

$$w \models \Box\varphi \iff \forall w'.\ R(w,w') \Rightarrow w' \models \varphi \qquad w \models \Diamond\varphi \iff \exists w'.\ R(w,w') \wedge w' \models \varphi$$

They are duals, $\Diamond\varphi \equiv \neg\Box\neg\varphi$, just like $\exists \equiv \neg\forall\neg$. Axioms correspond to properties of $R$:

| Axiom | Formula | Holds when $R$ is |
| --- | --- | --- |
| K | $\Box(\varphi \Rightarrow \psi) \Rightarrow (\Box\varphi \Rightarrow \Box\psi)$ | always |
| T | $\Box\varphi \Rightarrow \varphi$ | reflexive |
| 4 | $\Box\varphi \Rightarrow \Box\Box\varphi$ | transitive |

**For the ledger**: worlds = ledger states, $R$ = "one script run leads there" ($T$, which is reflexive because a failed run stutters). With $R^*$ ("any number of runs") as the relation, $\Box\varphi$ reads "$\varphi$ holds in every state reachable from here". Applied at the initial state, that is exactly an invariant.

### 14. Dynamic logic (PDL): the natural logic for scripts

PDL puts **programs inside the modalities**. For a program $\alpha$:

$$[\alpha]\varphi:\ \text{after every run of } \alpha,\ \varphi \qquad \langle\alpha\rangle\varphi:\ \text{some run of } \alpha \text{ ends in } \varphi$$

Programs are built from the scripts:

$$\alpha ::= S_i \mid \alpha;\beta \mid \alpha \cup \beta \mid \alpha^* \mid \varphi?$$

(sequence, nondeterministic choice, any number of repetitions, test). Everything `prove-system` does is a PDL formula:

| Statement | PDL |
| --- | --- |
| Hoare triple $\{P\}S\{Q\}$ | $P \Rightarrow [S]\,Q$ |
| one script's property (`prove`) | $[S]\,\varphi$, with $\varphi$ allowed to mention the pre-state |
| the system program | $\Sigma \equiv S_1 \cup \dots \cup S_m$ |
| invariant $P$ | $I \Rightarrow [\Sigma^*]\,P$ |
| step property $\psi$ | $I \Rightarrow [\Sigma^*]\,[\Sigma]\,\psi$ |
| commutativity | $[S_1;S_2]\varphi \iff [S_2;S_1]\varphi$ for all $\varphi$ |
| reachability ("bob can get 50") | $I \Rightarrow \langle\Sigma^*\rangle\,(b \ge 50)$ |
| "funds are never stuck" | $[\Sigma^*]\,\langle\Sigma^*\rangle\,(\mathit{bal}(\mathit{escrow}) = 0)$ |

The **induction axiom of PDL** is the induction rule of §6:

$$\big(P \wedge [\Sigma^*](P \Rightarrow [\Sigma]P)\big) \Rightarrow [\Sigma^*]P$$

> **Key idea.**
>
> If you learn only one extra logic, learn PDL. It says "which programs, in which order", and the ledger's whole question is "what can any sequence of these scripts do?".

### 15. Temporal logic: LTL

LTL talks about **one infinite trace** $s_0 s_1 s_2\dots$:

| Operator | Meaning at position $i$ |
| --- | --- |
| $\mathsf{X}\varphi$ | $\varphi$ at $i+1$ (next) |
| $\mathsf{G}\varphi$ | $\varphi$ at every $j \ge i$ (globally) |
| $\mathsf{F}\varphi$ | $\varphi$ at some $j \ge i$ (finally) |
| $\varphi\,\mathsf{U}\,\psi$ | $\psi$ at some $j \ge i$, and $\varphi$ at every position before it (until) |
| $\mathsf{Y}\varphi$, $\mathsf{O}\varphi$, $\mathsf{H}\varphi$, $\varphi\,\mathsf{S}\,\psi$ | past versions: yesterday, once, historically, since |

with $\mathsf{F}\varphi \equiv \mathit{true}\,\mathsf{U}\,\varphi$ and $\mathsf{G}\varphi \equiv \neg\mathsf{F}\neg\varphi$. A system satisfies $\varphi$ when *every* trace does.

**Safety vs liveness** (Alpern–Schneider): every property is the intersection of the two kinds.

* **Safety**: "nothing bad happens". A violation has a *finite* bad prefix. Invariants are $\mathsf{G}\,P$, and they are checked by induction, CHC or BMC.
* **Liveness**: "something good eventually happens", for example $\mathsf{F}\varphi$ or $\mathsf{G}\mathsf{F}\varphi$. A violation is an *infinite* trace, which in a finite-state system is a **lasso**: a prefix followed by a loop.

Ledger examples:

| English | LTL |
| --- | --- |
| no user is ever negative | $\mathsf{G}\ \forall u.\ \mathit{bal}(u) \ge 0$ |
| fees never decrease | $\mathsf{G}\ (\mathit{bal}(f) \le \mathsf{X}\,\mathit{bal}(f))$ (a step property) |
| bob withdraws only after some deposit | $\mathsf{G}(\mathit{ran}(\textsf{withdraw}) \Rightarrow \mathsf{O}\,\mathit{ran}(\textsf{deposit}))$ (needs an event/history counter) |
| once frozen, the account stays untouched until unfrozen | $\mathsf{G}(\mathit{frozen} \Rightarrow (\delta_u = 0)\ \mathsf{U}\ \mathit{unfrozen})$ |

> **Watch out.**
>
> **Liveness has little meaning for a bare ledger.** The environment chooses which script runs next, and nothing forces any script to run, so $\mathsf{F}\varphi$ is false as soon as one trace never does the good thing. Liveness becomes meaningful only with **fairness** assumptions ("a pending payout is eventually executed"), which describe the application around the ledger, not the scripts. Past-time LTL is different: it only needs **ghost history** (counters such as "number of deposits so far" updated by each script), and then it compiles to plain invariants. That is the "history counters" item in `prove.md`'s "Not yet".

### 16. Branching time: CTL

CTL quantifies over **paths** from a state: $\mathsf{A}$ (all paths) and $\mathsf{E}$ (some path), each immediately followed by a temporal operator.

| Formula | Meaning | Ledger reading |
| --- | --- | --- |
| $\mathsf{AG}\,\varphi$ | on all paths, always | an invariant |
| $\mathsf{EF}\,\varphi$ | some path eventually | reachability: "bob *can* get 50" (BMC, §9: 3 steps) |
| $\mathsf{AG}\,\mathsf{EF}\,\varphi$ | from every reachable state, $\varphi$ stays reachable | **funds never stuck**, resettability |
| $\mathsf{AG}(\varphi \Rightarrow \mathsf{AX}\,\psi)$ | every step from a $\varphi$-state gives $\psi$ | a step property under a guard |
| $\mathsf{EG}\,\varphi$ | some path where $\varphi$ holds forever | trivially true via stutter, if $\varphi$ holds now |

**Example: are fees stuck?** $\mathsf{AG}\,\mathsf{EF}(\mathit{bal}(f) = 0)$ is **false** for the wallet. Once a fee has been paid, $\mathit{bal}(f) > 0$ and the proved step property `fees_never_decrease`, $\mathsf{AG}(\mathit{bal}(f) \le \mathsf{AX}\,\mathit{bal}(f))$, shows it can never return to 0. The witness is the reachable state after `deposit; fee`. This is the shape of a real audit question: "can money paid into this account ever leave it?"

**LTL vs CTL.** Neither contains the other. $\mathsf{AG}\,\mathsf{EF}\varphi$ is not expressible in LTL, and $\mathsf{F}\mathsf{G}\varphi$ is not expressible in CTL. CTL\* and the **μ-calculus** contain both. The μ-calculus writes fixpoints directly, $\mathit{Reach} = \mu X.\ I \vee \langle T^{-1}\rangle X$ and $\mathsf{AG}P = \nu X.\ P \wedge [T]X$, which is the language underneath all of these.

### 17. Which logic for which question

| Question about a set of scripts | Logic | Technique | Numscript today |
| --- | --- | --- | --- |
| does one run satisfy $\varphi(\mathit{before}, \mathit{after})$? | FOL / Hoare | QF-LIA, one `check-sat` | ✓ `prove` |
| is $P$ true in every reachable state? | $\mathsf{AG}P$, $[\Sigma^*]P$ | induction with user strengthening | ✓ `prove-system inv` |
| does every reachable step satisfy $\psi$? | $\mathsf{AG}\,[\Sigma]\psi$ | induction plus one step | ✓ `step` |
| find the invariant for me | CHC | Spacer (IC3/PDR) | ✗ §8 |
| shortest real trace to a bad state | $\mathsf{EF}\,\mathit{Bad}$ | BMC | ✗ §9 |
| can state $X$ be reached at all? | $\mathsf{EF}X$, $\langle\Sigma^*\rangle X$ | BMC (bounded), CHC (exact) | ✗ |
| funds never stuck | $\mathsf{AG}\,\mathsf{EF}$ | nested fixpoints, or a ranking argument | ✗ |
| do these scripts commute / is $S$ idempotent? | 2-safety | self-composition | ✗ §12 |
| conservation over all users | FO + sums | ghost variables | ✗ §11(c) |
| "only after a deposit" | past LTL | ghost history counters | ✗ §15 |
| something eventually happens | LTL liveness | needs fairness; lassos | not meaningful without an environment model |

## Part VII — A catalogue of multi-script examples

The examples above, in one place. ✓ = real numscript output; z3 = hand-written SMT, real z3 output.

| # | Scripts | Question (math) | Answer | Source |
| --- | --- | --- | --- | --- |
| 1 | wallet (4) | $I \Rightarrow [\Sigma^*](P_1\wedge P_2\wedge P_3\wedge P_4)$ | proved | ✓ §7.1 |
| 2 | wallet (4) | $[\Sigma^*]P_3$ without $P_4$ | CTI $b{=}51$, unreachable | ✓ §7.2 |
| 3 | wallet + advance | $[\Sigma^*]\,\forall u.\,\mathit{bal}(u)\ge 0$ | CTI $b{=}1$ (unreachable, real bug) | ✓ §7.3 |
| 4 | wallet + advance | $\mathsf{EF}(a<0 \vee b<0)$ | trace `advance` at depth 1 | z3 §9 |
| 5 | wallet + deposit\_n | $[\texttt{deposit\_n}](\mathit{success}\Rightarrow \nu_n > 0)$ | counterexample $\nu_n=0$ | ✓ §7.4 |
| 6 | p2p (4, any user) | $\forall u \in \texttt{users:*}.\ \mathit{bal}(u)\ge 0$ | proved for all users | ✓ §7.5 |
| 7 | p2p | $[\texttt{payout}]\ \delta_{treasury} \ge 0$ | $\$from = @treasury$ | ✓ §7.5 |
| 8 | p2p + advance | users non-negative | witness $\$id = \texttt{fresh0}$ | ✓ §7.6 |
| 9 | wallet (4) | infer $\mathit{Inv}$ with $\mathit{Inv} \wedge (a<0\vee b<0 \vee f<0) \Rightarrow \bot$ | $a,b,f \ge 0$ | z3 §8 |
| 10 | wallet (4) | infer conservation | $w+a+b+f=0$ | z3 §8 |
| 11 | wallet (4) | infer for $w > 0$ | diverges | z3 §8 |
| 12 | wallet (4) | $\mathsf{EF}(b \ge 50)$ | 3 steps: deposit; transfer; transfer | z3 §9 |
| 13 | wallet (4) | $w \le 0$ $k$-inductive? | no for $k = 1..5$ (stutter); strengthened is 1-inductive | z3 §10 |
| 14 | transfer, fee | $S_2\circ S_1 = S_1 \circ S_2$ | no ($a = 39$); yes if $a \ge 40$ | z3 §12 |
| 15 | any-user transfer | $\forall u$ preserved, arrays | unsat (preserved); with overdraft: sat | z3 §11 |
| 16 | wallet | $\mathsf{AG}\,\mathsf{EF}(\mathit{bal}(f) = 0)$ | false: fees never decrease | §16 |

## Further reading

* A. Bradley, Z. Manna, *The Calculus of Computation*. FOL, theories, Hoare logic, invariants: the best single book for this project.
* D. Kroening, O. Strichman, *Decision Procedures*. How SMT solvers decide LIA, arrays, combinations.
* C. Baier, J.-P. Katoen, *Principles of Model Checking*. Transition systems, LTL, CTL, safety and liveness, BMC.
* M. Huth, M. Ryan, *Logic in Computer Science*. A gentle introduction to modal, temporal and Hoare logic.
* D. Harel, D. Kozen, J. Tiuryn, *Dynamic Logic*. PDL.
* A. Bradley, "SAT-Based Model Checking without Unrolling" (IC3), 2011; A. Komuravelli et al., "SMT-Based Model Checking for Recursive Programs" (Spacer), 2014.
* M. Sheeran, S. Singh, G. Stålmarck, "Checking Safety Properties Using Induction and a SAT-Solver" (k-induction), 2000.
* M. Clarkson, F. Schneider, "Hyperproperties", 2010.
* C. Barrett, P. Fontaine, C. Tinelli, *The SMT-LIB Standard, Version 2.6*.

# Guide 3 — Constrained Horn clauses

>
> Horn clauses turn **"find me an invariant"** into a solver question. Today `prove-system` makes *you* write the invariants and only checks them. A CHC solver (z3's Spacer) *infers* them. Every output below is real z3 5.5.0 output on hand-written problems. *(not implemented in numscript)*
>

## 1. From propositional Horn to CHC

**Propositional Horn clause**: an implication whose body is a conjunction of atoms and whose head is one atom or $\bot$:

$$p_1 \wedge p_2 \wedge \dots \wedge p_k \Rightarrow q \qquad\text{or}\qquad p_1 \wedge \dots \wedge p_k \Rightarrow \bot$$

Satisfiability of propositional Horn clauses is decidable in linear time by unit propagation: start from the facts, fire rules, and check whether $\bot$ is derived. The **least model** is the set of everything that is derivable.

**Constrained Horn clause (CHC)**: the atoms become **unknown predicates over integers**, and each clause carries a **constraint** $\varphi$ in a theory (for us linear integer arithmetic). All variables are universally quantified:

$$\forall \vec x.\ \Big(\varphi(\vec x) \wedge P_1(\vec x_1) \wedge \dots \wedge P_k(\vec x_k) \Rightarrow H(\vec x_0)\Big), \qquad H \text{ a predicate or } \bot$$

* **Solving** means finding an *interpretation* of every unknown predicate (a formula for each) that makes all the clauses valid.
* **sat**: such formulas exist. They are **inductive invariants**, and `get-model` prints them.
* **unsat**: none exists. The least model, i.e. the *reachable states*, hits $\bot$, so a bad state is reachable.
* A clause is **linear** if its body has at most one predicate ($k \le 1$). Transition systems give linear CHC. Recursive procedures give nonlinear CHC ($k \ge 2$).

> **Key idea.**
>
> CHC is "logic programming over integers". The least model of the clauses is $\mathit{Reach} = \mu X.\ I \cup \mathrm{post}(X)$, the least fixpoint from the μ-calculus. A solution of the clauses is any inductive over-approximation of that fixpoint which avoids $\bot$. So a CHC solver is a **fixpoint engine**: this is the practical face of the μ-calculus.

## 2. A transition system as three clauses

For $\mathcal{T} = (S, I, T)$ and a set of bad states $\mathit{Bad}$:

$$\textbf{init: } I(s) \Rightarrow \mathit{Inv}(s) \qquad \textbf{step: } \mathit{Inv}(s) \wedge T(s,s') \Rightarrow \mathit{Inv}(s') \qquad \textbf{query: } \mathit{Inv}(s) \wedge \mathit{Bad}(s) \Rightarrow \bot$$

Compare with the induction check `prove-system` does: there $\mathit{Inv}$ is *given* by you, and the solver only checks the step clause. Here $\mathit{Inv}$ is an **unknown**. With several scripts, write one step clause per script; a failed run changes nothing, so it adds no clause.

In SMT-LIB2: `(set-logic HORN)`, `declare-fun` for each unknown predicate, one `(assert (forall … (=> body head)))` per clause.

## 3. First example: parity

$x := 0$, then repeatedly $x := x + 2$. Can $x = 7$?

```smt
; x := 0; loop { x := x + 2 }   — can x ever be 7?
(set-logic HORN)
(declare-fun Inv (Int) Bool)
(assert (forall ((x Int)) (=> (= x 0) (Inv x))))                 ; init
(assert (forall ((x Int) (x1 Int)) (=> (and (Inv x) (= x1 (+ x 2))) (Inv x1))))  ; step
(assert (forall ((x Int)) (=> (and (Inv x) (= x 7)) false)))     ; query
(check-sat)
(get-model)
```

```text
sat
(
  (define-fun Inv ((x!0 Int)) Bool
    (and (not (= x!0 5)) (not (= x!0 7)) (not (<= x!0 (- 1)))
         (not (= x!0 1)) (not (= x!0 3))))
)
```

`x!0` is the first argument. The invariant found is $x \ge 0 \wedge x \notin \{1,3,5,7\}$. It is ugly but correct: 7 can only come from 5, which is excluded, and so on down to 1. The "nice" invariant $x \bmod 2 = 0$ is not what Spacer chose. **Inferred invariants are valid but not always readable.** With the query $x = 6$ the answer is `unsat` (41 ms): 6 is reachable.

## 4. Ledger examples

#### 4.1 Wallet (from guide 2)

Spacer infers $a, b, f \ge 0$ and $w + a + b + f = 0$ in under 40 ms each. It **diverges** on $w > 0$ alone. See guide 2 §8.

#### 4.2 Escrow with any amount

Four scripts: `fund` ($@world \to @alice$, any $n \ge 0$), `lock` ($@alice \to @escrow$, $n$, needs $a \ge n$), `release` (all of escrow to `@bob`, i.e. `send [USD/2 *]`), `refund` (all of escrow back to `@alice`). The script variable $n$ is just one more universally quantified variable in its clause.

```smt
; Escrow: three scripts over a = @alice, e = @escrow, b = @bob, w = @world
;   fund:    @world  -> @alice  $n   (any n >= 0)
;   lock:    @alice  -> @escrow $n   (needs a >= n, n >= 0)
;   release: @escrow -> @bob    all of escrow (send [USD/2 *])
;   refund:  @escrow -> @alice  all of escrow
(set-logic HORN)
(declare-fun Inv (Int Int Int Int) Bool)
(assert (Inv 0 0 0 0))
(assert (forall ((w Int) (a Int) (e Int) (b Int) (n Int))
  (=> (and (Inv w a e b) (>= n 0)) (Inv (- w n) (+ a n) e b))))
(assert (forall ((w Int) (a Int) (e Int) (b Int) (n Int))
  (=> (and (Inv w a e b) (>= n 0) (>= a n)) (Inv w (- a n) (+ e n) b))))
(assert (forall ((w Int) (a Int) (e Int) (b Int))
  (=> (Inv w a e b) (Inv w a 0 (+ b (ite (> e 0) e 0)) ))))
(assert (forall ((w Int) (a Int) (e Int) (b Int))
  (=> (Inv w a e b) (Inv w (+ a (ite (> e 0) e 0)) 0 b))))
; query: escrow, alice or bob negative, or money created
(assert (forall ((w Int) (a Int) (e Int) (b Int))
  (=> (and (Inv w a e b) (or (< e 0) (< a 0) (< b 0) (not (= (+ w a e b) 0)))) false)))
(check-sat)
(get-model)
```

```text
sat
(
  (define-fun Inv ((x!0 Int) (x!1 Int) (x!2 Int) (x!3 Int)) Bool
    (and (not (<= x!3 (- 1))) (not (<= x!2 (- 1)))
         (not (>= (+ x!0 x!1 x!2 x!3) 1)) (not (<= (+ x!0 x!1 x!2 x!3) (- 1)))
         (not (<= x!1 (- 1)))))
)
```

Arguments $(w, a, e, b)$, so the inferred invariant is

$$b \ge 0 \;\wedge\; e \ge 0 \;\wedge\; a \ge 0 \;\wedge\; w + a + e + b = 0 .$$

That is exactly the `inv` set you would otherwise write by hand in a spec. Found in 42 ms.

#### 4.3 Several predicates: protocol phases

One predicate per **phase**: `Open` (deposits allowed) and `Closed` (only withdrawals). A `close` clause moves from one to the other:

```smt
; Two predicates: a two-phase protocol. Phase Open allows deposits; "close"
; moves to phase Closed where only withdrawals run. Inv per phase.
(set-logic HORN)
(declare-fun Open (Int Int) Bool)     ; w a
(declare-fun Closed (Int Int) Bool)
(assert (Open 0 0))
(assert (forall ((w Int) (a Int)) (=> (Open w a) (Open (- w 10) (+ a 10)))))      ; deposit 10
(assert (forall ((w Int) (a Int)) (=> (Open w a) (Closed w a))))                   ; close
(assert (forall ((w Int) (a Int)) (=> (and (Closed w a) (>= a 30)) (Closed (+ w 30) (- a 30)))))  ; withdraw 30
; query: after closing, can alice be negative or can money be created?
(assert (forall ((w Int) (a Int)) (=> (and (Closed w a) (or (< a 0) (not (= (+ w a) 0)))) false)))
(check-sat)
(get-model)
```

```text
sat
(
  (define-fun Closed ((x!0 Int) (x!1 Int)) Bool
    (and (not (>= (+ x!0 x!1) 1)) (not (<= x!1 (- 1))) (not (<= (+ x!0 x!1) (- 1)))))
  (define-fun Open ((x!0 Int) (x!1 Int)) Bool
    (and (not (>= (+ x!0 x!1) 1)) (not (<= x!1 (- 1))) (not (<= (+ x!0 x!1) (- 1)))))
)
```

$\mathit{Open}(w,a) \equiv \mathit{Closed}(w,a) \equiv a \ge 0 \wedge w + a = 0$. Multiple predicates give **per-phase invariants**. This is how you would model workflows built from several scripts (lock, then release) where some scripts may only run in some phases.

#### 4.4 History with ghost counters (diverged)

Ghost counters $D$ (total deposited) and $X$ (total withdrawn), with the claim $X \le D$:

```smt
; History via ghost counters: D = total deposited, X = total withdrawn.
; deposit: @world -> @alice 100 ; withdraw: @alice -> @world 50 (needs a >= 50)
; Claim: X <= D always (you never withdraw more than was deposited)
(set-logic HORN)
(declare-fun Inv (Int Int Int Int) Bool)   ; w a D X
(assert (Inv 0 0 0 0))
(assert (forall ((w Int) (a Int) (D Int) (X Int))
  (=> (Inv w a D X) (Inv (- w 100) (+ a 100) (+ D 100) X))))
(assert (forall ((w Int) (a Int) (D Int) (X Int))
  (=> (and (Inv w a D X) (>= a 50)) (Inv (+ w 50) (- a 50) D (+ X 50)))))
(assert (forall ((w Int) (a Int) (D Int) (X Int))
  (=> (and (Inv w a D X) (> X D)) false)))
(check-sat)
(get-model)
```

z3 did **not** answer within 20 s. The needed invariant, $X \le D \wedge a = D - X \wedge w = -a$, links the ghost counters to the balances, and Spacer did not find it in the time given. Lesson: **give hints**. Prove the linking equalities as `inv` first, or add them as extra conjuncts of the query.

## 5. How Spacer solves CHC (IC3/PDR in one page)

It keeps **frames** $F_0 = I,\ F_1, F_2, \dots$, each an over-approximation of the states reachable in at most $i$ steps, made of learned **lemmas** (linear inequalities).

1. If $F_k \wedge \mathit{Bad}$ is satisfiable, take that bad state $s$ and ask: can $F_{k-1}$ reach $s$ in one step?
2. If **no**, generalise $s$ to a lemma $\ell$ (a whole region that is unreachable in one step, found by **interpolation** or **Farkas' lemma** over the linear constraints) and add $\ell$ to $F_1..F_k$.
3. If **yes**, recurse on the predecessor. Reaching $F_0$ gives a real counterexample (`unsat`).
4. Push lemmas forward. When $F_i = F_{i+1}$, that frame is inductive: it is the invariant (`sat`).

**Farkas' lemma** gives the lemmas: a system of linear inequalities is infeasible iff a non-negative combination of them yields $0 < 0$ (or $0 \le c$ with $c < 0$). The coefficients of that combination are the certificate, and the generalised lemma is read off from them.

Safety of integer transition systems is undecidable, so Spacer can diverge (§4.1, §4.4). It is complete for finding counterexamples, though, given enough time.

## 6. Plan: generating CHC from numscript *(untested design)*

1. **State vector**: one integer per (account, asset) pair named in the system, plus the generic account per pattern, plus ghost counters if needed.
2. **One step clause per script**, with the body taken straight from today's encoder: the model $M_S$ defines $\mathit{after}$ from $\mathit{before}$ and the vars:
$$\mathit{Inv}(\vec\beta) \wedge M_S(\vec\beta, \vec\nu, \vec{\mathit{after}}) \Rightarrow \mathit{Inv}(\vec{\mathit{after}})$$
The `define-fun` DAG cannot be referenced inside a `forall`, so either inline it, or bind every definition as an extra universally quantified variable with an equality constraint.
3. **The query** is the negation of each `inv`.
4. **sat**: print the inferred $\mathit{Inv}$ translated back to spec syntax (`bal(@a, USD/2) >= 0 …`), then re-check it with the existing induction loop. This is a free soundness cross-check.
5. **unsat**: extract a trace (`(set-option :produce-proofs true)` and `get-proof`, or run BMC up to the depth Spacer reached) and **replay it on the VM**, as `prove` already does.
6. **Account and string variables**: the candidate encoding works unchanged per clause, because the candidates are a finite set.

Example of the CLI this could give: *(proposed syntax)* `numscript prove-system --infer wallet.spec *.num` → "inferred: bal(@world) + bal(@users:alice) + … == 0, bal(@users:*) >= 0".

## 7. Cheat sheet

| Concept | Math | SMT-LIB2 |
| --- | --- | --- |
| unknown predicate | $\mathit{Inv} \subseteq \mathbb{Z}^n$ | `(declare-fun Inv (Int Int) Bool)` |
| fact | $\mathit{Inv}(0,0)$ | `(assert (Inv 0 0))` |
| rule | $\forall\vec x.\ \varphi \wedge \mathit{Inv}(\vec x) \Rightarrow \mathit{Inv}(\vec x')$ | `(assert (forall (...) (=> (and phi (Inv ...)) (Inv ...))))` |
| query | $\forall\vec x.\ \mathit{Inv}(\vec x) \wedge \mathit{Bad} \Rightarrow \bot$ | `(=> (and (Inv ...) bad) false)` |
| sat | safe; the model is the invariant | `get-model` → `define-fun Inv` |
| unsat | unsafe; bad state reachable | `get-proof` (with `:produce-proofs`) |
| `x!i` | $i$-th argument of the predicate | |
| `(not (<= x (- 1)))` | $x \ge 0$ | |

Further reading: Bjørner, Gurfinkel, McMillan, Rybalchenko, "Horn Clause Solvers for Program Verification" (2015); Komuravelli, Gurfinkel, Chaki, "SMT-Based Model Checking for Recursive Programs" (Spacer, 2014); Bradley, "SAT-Based Model Checking without Unrolling" (IC3, 2011).

# Guide 4 — Inside SAT/SMT solvers, and the μ-calculus

>
> Two independent appendices:
>
> * **A. SAT/SMT internals**: what z3 does with the problems the prover sends it. Read it to understand speed, timeouts and `unknown`.
> * **B. The μ-calculus**: the fixpoint logic underneath invariants, CTL and Horn clauses. Read it to understand *why* induction and CHC work.
>
> Real outputs (z3 statistics, the Python fixpoint run) are marked as such. Small traces worked by hand are marked *(by hand)*.
>

## A. Inside a SAT/SMT solver

### A.1 SAT: the problem

Given a propositional formula, is there an assignment of true/false to its variables that makes it true? Solvers expect **CNF** (conjunctive normal form): a conjunction of **clauses**, each a disjunction of **literals** ($x$ or $\neg x$).

$$(x_1 \vee \neg x_2) \wedge (x_2 \vee x_3) \wedge (\neg x_1 \vee \neg x_3)$$

SAT is NP-complete, but modern solvers handle millions of clauses on structured problems.

### A.2 Tseitin: any formula to CNF in linear size

Expanding a formula to CNF can blow up exponentially. The **Tseitin** transformation introduces one fresh variable per subformula and states its definition as clauses. The result is *equisatisfiable*, not equivalent, and only linearly bigger.

Example: $(a \wedge b) \vee \neg c$. Introduce $t \leftrightarrow (a \wedge b)$:

$$\underbrace{(\neg t \vee a) \wedge (\neg t \vee b) \wedge (t \vee \neg a \vee \neg b)}_{t \,\leftrightarrow\, a \wedge b} \;\wedge\; \underbrace{(t \vee \neg c)}_{\text{root}}$$

> **Key idea.**
>
> The prover's `define-fun` DAG plays the same role: a name for every subterm, shared rather than copied. A problem with hundreds of `define-fun`s is still small for the solver.

### A.3 DPLL

The classic search, with three rules:

1. **Unit propagation**: if every literal of a clause is false except one unassigned literal $\ell$, then $\ell$ must be true.
2. **Decide**: pick an unassigned variable and try a value.
3. **Backtrack**: on a conflict (a clause with all literals false), undo the last decision and try the other value.

### A.4 CDCL: what modern solvers actually do

*Conflict-Driven Clause Learning* improves DPLL with:

* **The implication graph**: for every propagated literal, the solver remembers *which clause* forced it.
* **Conflict analysis**: on a conflict, walk the graph backwards to a cut (usually the *first unique implication point*, 1-UIP) and derive a **learned clause** that prevents the same conflict again.
* **Non-chronological backjumping**: jump back to the decision level where the learned clause becomes unit, which can skip many levels.
* **Heuristics**: VSIDS (prefer variables involved in recent conflicts), restarts, phase saving, and watched literals (two watches per clause make propagation cheap).

A worked trace *(by hand)* on

$$C_1 = (\neg a \vee b),\ C_2 = (\neg a \vee c),\ C_3 = (\neg b \vee \neg c \vee d),\ C_4 = (\neg d \vee e),\ C_5 = (\neg d \vee \neg e)$$

| Step | Event | Assignment |
| --- | --- | --- |
| 1 | decide $a$ (level 1) | $a$ |
| 2 | $C_1$ unit gives $b$; $C_2$ unit gives $c$ | $a, b, c$ |
| 3 | $C_3$ unit gives $d$ | $a,b,c,d$ |
| 4 | $C_4$ gives $e$; $C_5$ is now all false: **conflict** | |
| 5 | analyse: resolve $C_5$ with $C_4$ on $e$ to get $(\neg d)$. $d$ is the **first unique implication point** (every path from the decision $a$ to the conflict goes through $d$), so learn $(\neg d)$ | |
| 6 | $(\neg d)$ is unit at level 0: backjump to level 0 and assert $\neg d$ | $\neg d$ |
| 7 | $C_3$ is now $(\neg b \vee \neg c)$. Deciding $a$ again propagates $b$, $c$ and conflicts on $C_3$; analysis learns $(\neg a)$ | $\neg d, \neg a$ |
| 8 | no conflict remains: e.g. $\neg a, \neg d$ with $b, c, e$ arbitrary is a **model** (sat) | |

Every learned clause is a **resolution** of the clauses involved. That is why a SAT solver's `unsat` comes with a resolution proof.

### A.5 SMT: DPLL(T), also called CDCL(T)

SMT adds **theories** (arithmetic, arrays, …) on top of CDCL:

1. **Boolean abstraction**: every theory atom becomes a propositional variable. From the first guide's `check.ir`:
$$p \equiv (\beta_{src} < 0),\quad q \equiv (100 < \text{av}),\quad r \equiv (\textit{pulled} = 100)$$
2. The SAT engine finds an assignment of the Booleans, for example $p, \neg q, \neg r$.
3. The **theory solver** checks whether that *conjunction of literals* is consistent in $\mathbb{Z}$:
$$\beta_{src} < 0 \;\wedge\; \neg(100 < \text{av}) \;\wedge\; \textit{pulled} \ne 100 \;\wedge\; \text{av} = \mathrm{max}_0(\beta_{src}) \dots$$
4. If it is inconsistent, the theory solver returns a small **explanation** (a subset of the literals that already conflict). Its negation is learned as a clause. If it is consistent, the model is found.
5. **Theory propagation**: the theory can also *force* literals early. From $x < 0$ it follows that $x < 5$ must be true.

**`ite` terms** are lifted: a fresh variable $v$ for $(\mathsf{ite}\ c\ a\ b)$, with the clauses $c \Rightarrow v = a$ and $\neg c \Rightarrow v = b$. Every `ite` the prover emits becomes a Boolean decision for the SAT engine.

### A.6 The theory solvers that matter here

**Linear real arithmetic: general simplex.** The method of Dutertre and de Moura, used by z3. Each atom $\sum a_i x_i \bowtie c$ gets a slack variable $s = \sum a_i x_i$ and a bound $s \bowtie c$. A pivoting procedure either finds a point that satisfies every bound, or finds an infeasible row. Its coefficients are a **Farkas certificate**, a non-negative combination of the constraints that gives $0 < 0$, and that certificate is the explanation of A.5 step 4.

**Linear integer arithmetic.** Solve the real relaxation first. If a variable is fractional, $x = 2.5$, then:

* **branch**: split $x \le 2 \ \vee\ x \ge 3$ (branch and bound);
* **cut**: add a Gomory cut, valid over $\mathbb{Z}$, that excludes the fractional point;
* **GCD test**: $2x + 4y = 7$ has no integer solution because $\gcd(2,4) = 2 \nmid 7$.

`div` and `mod` by a constant are eliminated: $q = x \operatorname{div} 3$ becomes $3q \le x < 3q + 3$, and $x \bmod 3 = x - 3q$.

**Uninterpreted functions: congruence closure.** Union-find over terms, with the rule $a = b \Rightarrow f(a) = f(b)$.

**Arrays.** Instantiate the read-over-write axioms (guide 2 §2) lazily, for the `select`/`store` pairs that occur.

### A.7 Combining theories: Nelson–Oppen

With several theories (say LIA and arrays), each solver works on its own literals. They **exchange equalities** between shared variables until neither can deduce more. This needs the theories to be *stably infinite*. For *non-convex* theories (LIA is one: $x \in \{1,2\}$ implies $x = 1 \vee x = 2$, but neither on its own) the exchange needs case splits. z3 uses *model-based theory combination*: it guesses the equalities from the current candidate model and repairs them lazily.

### A.8 Reading z3's statistics (real output)

`z3 -st` on the first guide's `check.ir` problem (`always: success`):

```text
sat
(:arith-assert-redundant 1
 :arith-lower            2
 :arith-make-feasible    3
 :arith-max-columns      5
 :binary-propagations    1
 :decisions              2
 :final-checks           1
 :max-memory             18.22
 :memory                 17.86
 :mk-bool-var            3
 :mk-clause-binary       5
 :num-allocs             90685
 :num-checks             1
 :propagations           1
 :rlimit-count           342
 :time                   0.00
 :total-time             0.01)
```

| Counter | Meaning |
| --- | --- |
| `decisions` | Boolean decisions (A.3 step 2); here 2 |
| `propagations`, `binary-propagations` | unit propagations |
| `conflicts` (absent here) | conflicts analysed; the main cost driver on hard problems |
| `arith-make-feasible` | simplex feasibility calls |
| `mk-bool-var`, `mk-clause-binary` | size of the Boolean skeleton after Tseitin |
| `rlimit-count` | deterministic work counter; stable across machines, unlike `time` |

> **Reading the output.**
>
> **Why prover problems are usually easy, and when they are not.** They are QF-LIA with few Booleans: mostly `ite` chains over linear terms, solved in milliseconds. Cost grows with **(1)** the number of `ite` (each a Boolean split), so many account-var candidates or long merge chains are expensive; **(2)** `div`/`mod` (integer branching); and **(3)** the number of distinct accounts. To find out why a problem is slow, watch `conflicts` and `decisions`.

### A.9 Why `unknown`

* **QF-LIA**: decidable, so `unknown` only means a resource limit (`-t:` timeout, `rlimit`).
* **Quantifiers** (E-matching, MBQI): incomplete. `unknown` can mean "gave up".
* **Non-linear arithmetic**: undecidable over $\mathbb{Z}$. `unknown` is normal.
* **CHC/Spacer**: may diverge and never answer (guide 3 §4.4).

## B. The μ-calculus

### B.1 Fixpoints of monotone functions

Let $S$ be the set of states and $2^S$ its subsets, ordered by $\subseteq$, which makes them a complete lattice. A function $f : 2^S \to 2^S$ is **monotone** if $Z \subseteq Z' \Rightarrow f(Z) \subseteq f(Z')$.

**Knaster–Tarski.** A monotone $f$ has a least and a greatest fixpoint:

$$\mu f = \bigcap \{ Z \mid f(Z) \subseteq Z \} \qquad\qquad \nu f = \bigcup \{ Z \mid Z \subseteq f(Z) \}$$

**Kleene iteration.** On a finite $S$, compute them by iterating:

$$\mu f:\ \emptyset \subseteq f(\emptyset) \subseteq f^2(\emptyset) \subseteq \dots \text{ until stable} \qquad \nu f:\ S \supseteq f(S) \supseteq f^2(S) \supseteq \dots$$

> **Key idea.**
>
> **Intuition.** $\mu$ is "reachable in **finitely** many steps" (eventually, inductive). $\nu$ is "can go on **forever**" (always, coinductive). Least fixpoints talk about finite behaviour, greatest about infinite.

### B.2 Syntax and semantics

$$\varphi ::= p \mid \neg p \mid \varphi \wedge \varphi \mid \varphi \vee \varphi \mid \Diamond\varphi \mid \Box\varphi \mid X \mid \mu X.\,\varphi \mid \nu X.\,\varphi$$

The bound variable $X$ must occur **positively** (under an even number of negations), so that the function is monotone. Over a transition relation $T$:

$$[\![\Diamond\varphi]\!] = \{s \mid \exists s'.\ T(s,s') \wedge s' \in [\![\varphi]\!]\} \qquad [\![\Box\varphi]\!] = \{s \mid \forall s'.\ T(s,s') \Rightarrow s' \in [\![\varphi]\!]\}$$

$$[\![\mu X.\,\varphi]\!] = \mu\big(Z \mapsto [\![\varphi]\!]_{X := Z}\big) \qquad [\![\nu X.\,\varphi]\!] = \nu\big(Z \mapsto [\![\varphi]\!]_{X := Z}\big)$$

### B.3 Everything else is a fixpoint

| Logic | μ-calculus |
| --- | --- |
| $\mathsf{EF}\,\varphi$ (can reach) | $\mu X.\ \varphi \vee \Diamond X$ |
| $\mathsf{AG}\,\varphi$ (invariant) | $\nu X.\ \varphi \wedge \Box X$ |
| $\mathsf{EG}\,\varphi$ (some path, forever) | $\nu X.\ \varphi \wedge \Diamond X$ |
| $\mathsf{AF}\,\varphi$ (all paths, eventually) | $\mu X.\ \varphi \vee (\Box X \wedge \Diamond\mathit{true})$ |
| $\mathsf{E}[\varphi\ \mathsf{U}\ \psi]$ | $\mu X.\ \psi \vee (\varphi \wedge \Diamond X)$ |
| $\mathsf{AG}\,\mathsf{EF}\,\varphi$ (never stuck) | $\nu Y.\ (\mu X.\ \varphi \vee \Diamond X) \wedge \Box Y$ |
| $\mathsf{EGF}\,p$ (infinitely often, fairness) | $\nu Y.\ \mu X.\ (p \wedge \Diamond Y) \vee \Diamond X$ (alternation depth 2) |
| reachable states (forward) | $\mathit{Reach} = \mu X.\ I \cup \mathrm{post}(X)$ |
| PDL $[\alpha^*]\varphi$ | $\nu X.\ \varphi \wedge [\alpha]X$ |

**Alternation depth** (how $\mu$ and $\nu$ nest into each other) measures difficulty. LTL and CTL fit in low alternation. Model checking a formula of alternation depth $d$ on a finite system costs roughly $O(|S|^d)$ with naive iteration.

### B.4 Induction *is* a fixpoint rule

**Park's principle**, the dual halves of Knaster–Tarski:

$$f(Z) \subseteq Z \;\Rightarrow\; \mu f \subseteq Z \qquad\qquad Z \subseteq f(Z) \;\Rightarrow\; Z \subseteq \nu f$$

Take $f(Z) = I \cup \mathrm{post}(Z)$. The left rule says:

$$I \subseteq Z \ \wedge\ \mathrm{post}(Z) \subseteq Z \;\Rightarrow\; \mathit{Reach} \subseteq Z .$$

That is **exactly** the induction check of `prove-system`: base ($I \subseteq Z$) plus step ($\mathrm{post}(Z) \subseteq Z$). An inductive invariant is a **pre-fixpoint** of $f$. A **CHC solution** (guide 3) is a pre-fixpoint over integers that avoids $\mathit{Bad}$. Spacer searches for one rather than computing $\mu f$ itself, which may need infinitely many iterations.

### B.5 A Kleene iteration you can run (real output)

A tiny ledger: one wallet balance $x \in \{0..8\}$, with three scripts. `deposit` does $x{+}3$ when $x + 3 \le 8$; `spend` does $x{-}2$ when $x \ge 2$; `fee` does $x{-}5$ when $x \ge 5$. A failed run stutters.

```text
# Tiny ledger abstraction: one wallet balance x in 0..8.
# deposit: x := x + 3 if x + 3 <= 8 ;  spend: x := x - 2 if x >= 2 ; fee: x := x - 5 if x >= 5
S = range(0, 9)
def post(x):
    out = {x}                      # a failed run stutters
    if x + 3 <= 8: out.add(x + 3)
    if x >= 2: out.add(x - 2)
    if x >= 5: out.add(x - 5)
    return out
def EX(Z): return {x for x in S if post(x) & Z}        # <>Z: some successor in Z
def AX(Z): return {x for x in S if post(x) <= Z}       # []Z: all successors in Z
def lfp(f):
    Z, i = set(), 0
    while True:
        N = f(Z); print(f"  X{i+1} = {sorted(N)}"); i += 1
        if N == Z: return Z
        Z = N
def gfp(f):
    Z, i = set(S), 0
    while True:
        N = f(Z); print(f"  X{i+1} = {sorted(N)}"); i += 1
        if N == Z: return Z
        Z = N
print("Reach = mu X. {0} u post(X)")
R = lfp(lambda X: {0} | {y for x in X for y in post(x)})
print("EF(x=1) = mu X. (x=1) or <>X")
ef = lfp(lambda X: {1} | EX(X))
print("AG(x != 7) = nu X. (x != 7) and []X")
ag = gfp(lambda X: {x for x in S if x != 7} & AX(X))
print("AG EF(x=0) = nu Y. EF(x=0) and []Y, with EF(x=0) = mu X. (x=0) or <>X")
ef0 = lfp(lambda X: {0} | EX(X))
agef = gfp(lambda Y: ef0 & AX(Y))
print("Reach subset of AG EF(x=0)?", set(R) <= agef)
```

```text
Reach = mu X. {0} u post(X)
  X1 = [0]
  X2 = [0, 3]
  X3 = [0, 1, 3, 6]
  X4 = [0, 1, 3, 4, 6]
  X5 = [0, 1, 2, 3, 4, 6, 7]
  X6 = [0, 1, 2, 3, 4, 5, 6, 7]
  X7 = [0, 1, 2, 3, 4, 5, 6, 7, 8]
  X8 = [0, 1, 2, 3, 4, 5, 6, 7, 8]
EF(x=1) = mu X. (x=1) or <>X
  X1 = [1]
  X2 = [1, 3, 6]
  X3 = [0, 1, 3, 5, 6, 8]
  X4 = [0, 1, 2, 3, 5, 6, 7, 8]
  X5 = [0, 1, 2, 3, 4, 5, 6, 7, 8]
  X6 = [0, 1, 2, 3, 4, 5, 6, 7, 8]
AG(x != 7) = nu X. (x != 7) and []X
  X1 = [0, 1, 2, 3, 4, 5, 6, 8]
  X2 = [0, 1, 2, 3, 5, 6, 8]
  X3 = [0, 2, 3, 5, 8]
  X4 = [0, 2, 5]
  X5 = [2]
  X6 = []
  X7 = []
AG EF(x=0) = nu Y. EF(x=0) and []Y, with EF(x=0) = mu X. (x=0) or <>X
  X1 = [0]
  X2 = [0, 2, 5]
  X3 = [0, 2, 4, 5, 7]
  X4 = [0, 1, 2, 4, 5, 6, 7]
  X5 = [0, 1, 2, 3, 4, 5, 6, 7, 8]
  X6 = [0, 1, 2, 3, 4, 5, 6, 7, 8]
  X1 = [0, 1, 2, 3, 4, 5, 6, 7, 8]
Reach subset of AG EF(x=0)? True
```

Reading it:

* **Reach** grows from $\{0\}$ and stabilises after 8 iterations: every state is reachable.
* **EF(x = 1)**: the states that can reach 1. That is all of them.
* **AG(x ≠ 7)**: the ν-iteration shrinks to $\emptyset$. From every state some sequence of scripts reaches 7, so $x \ne 7$ is an invariant from no state. This is consistent with 7 being in Reach.
* **AG EF(x = 0)**: everything. The wallet is never stuck: from every reachable state you can still get back to 0. The final line checks $\mathit{Reach} \subseteq \mathsf{AG\,EF}$.

### B.6 Infinite states: when iteration does not stop

With unbounded integers, Kleene iteration can go on forever. For $x := x + 2$ from 0 the iterates are $\{0\}, \{0,2\}, \{0,2,4\}, \dots$. There are three ways out:

* **widening** (abstract interpretation): jump to a limit, e.g. "$x \ge 0$", and check that it is a post-fixpoint;
* **IC3/PDR and CHC** (guide 3): search for an inductive pre-fixpoint directly, using lemmas;
* **user invariants** (today's `prove-system`): you supply the pre-fixpoint and the solver checks one step.

## Further reading

* D. Kroening, O. Strichman, *Decision Procedures* (2nd ed.): CDCL, DPLL(T), simplex, Nelson–Oppen.
* B. Dutertre, L. de Moura, "A Fast Linear-Arithmetic Solver for DPLL(T)", CAV 2006.
* L. de Moura, N. Bjørner, "Z3: An Efficient SMT Solver", TACAS 2008.
* J. Bradfield, C. Stirling, "Modal Mu-Calculi", *Handbook of Modal Logic*, 2007.
* E. A. Emerson, "Model Checking and the Mu-calculus", 1997.
* P. Cousot, R. Cousot, "Abstract Interpretation", POPL 1977 (widening).

