# GoIvy correctness findings

## Variable capture through an application’s function

**Fixed.** Substituting `P(a)` for `X` in `forall P. X` captured the free predicate variable `P`. Python Ivy’s `logic_util.substitute` raises `CaptureError` for this input. GoIvy accepted it because its variable collectors walked only the arguments of each application. They also missed variables bound inside a function-valued expression.

The collectors now visit the function expression and its arguments. For a constant function, they reuse the argument slice directly. Both `TestVariablesInApplicationFunction` and `TestSubstituteDetectsCaptureInApplicationFunction` failed before the change and pass with it.

## Lambda application left predicate parameters in the result

**Fixed.** Applying `lambda P, X. P(X)` to `q, a` returned `P(a)`. Python Ivy returns `q(a)`. The shared structural substitution routine visited each argument and reused the original function, so replacing or swapping function constants also failed.

Structural substitution now visits the function under the same substitution as its arguments. `TestLambdaApplySubstitutesPredicateParameter` and `TestSubstituteFunctionSymbolsSimultaneously` reproduced both wrong results before the fix and now pass.

## Distinct temporal conclusions discharged a proof goal

**Fixed.** A premise about `globally[left](p)` discharged a goal about `globally[right](p)`. The same error affected `eventually` and allowed `first` to match `next`. Both the trivial-goal check and the conclusion-matching check accepted these pairs. Python Ivy’s `logic_util.equal_mod_alpha` returns false for temporal operators.

Alpha comparison now uses child-by-child comparison only for the logical connectives and definition nodes that support it. All three cases in `TestProofGoalDoesNotDischargeTemporalConclusionsByShape` failed before the change and pass with it.
