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

## Definition pruning discarded declarations used by retained premises

**Fixed.** When a goal used `derived` and a premise defined `derived = base`, pruning retained the definition and discarded the declaration of `base`. An ordinary property premise referring to `base` had the same problem. Python Ivy’s `remove_unused_definitions_goal` retains the declaration in its original position.

Pruning now collects symbols from every retained premise, including compiled formulas, before examining earlier declarations. The backward scan restores premise order with a single reversal. `TestRemoveUnusedDefinitionsKeepsPremiseDependencies` verifies that the required declaration survives and an unrelated one is removed.

## Compiled schema declarations disappeared from proof contexts

**Fixed.** A schema declaring `type item` and `individual a : item` supplied neither declaration to an empty goal. Its local temporal proof module also lacked the parameter `a`. Compilation wraps sorts and declared symbols in `CompiledNode`. The proof code recognized the declarations but could not extract the wrapped values. Python Ivy returns both missing declarations and uses the declared constant as a local parameter.

`GoalDefines` now unwraps both declaration forms. `TestCompiledSchemaDeclarationsReachProofContext` compiles both premises and checks missing declarations, already-provided declarations, and the parameter list of the temporal proof module.

## Schema matching skipped obligations with different declarations

**Fixed.** A required premise declaring `a : item` matched an available premise declaring `b : item` when their conclusions agreed. `GoalSubgoals` consequently returned zero obligations. Python Ivy’s `goals_eq_mod_alpha` compares declaration kinds, declared symbols and uninterpreted sorts before comparing conclusions.

Schema matching now checks each declaration, including distinctions between fresh and ordinary constants. `TestGoalSubgoalsComparesSchemaDeclarations` verifies five formerly skipped obligations and two equivalent declarations that still discharge their obligations.

## Supplying a premise dropped its temporal model

**Fixed.** A proof of `M |= p` could supply a premise requiring `N |= p`, even if only `M` assumed `p`. GoIvy stripped the model from each conclusion before comparing them. It also accepted a plain formula in either position. Python Ivy compares the original conclusions and rejects all three matches.

Goal equivalence now requires two logic expressions before applying alpha comparison. `TestDropSuppliedPremsKeepsTemporalModelContext` checks all three former false matches through premise removal and confirms equal ordinary formulas still match.

## The checker reported plain OK after an isolate used sorry

**Fixed.** An invariant contradicted by its initializer printed `OK` when the isolate proof used `tactic sorry`. Python Ivy reports `OK, but used 'sorry'`. The tactic set a flag on the isolate’s module copy, while the checker printed the verdict using its outer configuration.

Checker-created module copies now report use of `sorry` to their enclosing checks. `TestCheckReportsSorryInIsolateProof` verifies the verdict and a subsequent clean check using the same configuration. The rebuilt native checker also printed the same qualified verdict as Python Ivy.

## Action selection rejected an export after checking it

**Fixed.** With `action=a`, GoIvy printed `PASS` for the invariant and assertion of exported action `a`, then exited with `a is not an exported action of any isolate`. Python Ivy exited successfully. GoIvy recorded the match on the isolate copy and checked for it on the outer module.

Isolates now report a selected export to their enclosing checks. `TestCheckSelectedExportAcrossIsolates` verifies a successful match and a subsequent file in which the action is missing. The rebuilt checker also reports `OK` on the original input.

## Failed checks leaked into subsequent files

**Fixed.** After a failed Ivy 1.6 property, checking `property true` in Ivy 1.7 with the same configuration returned `failed checks: 1`. Another failing property in Ivy 1.8 reported two failures. Each input contained only one property.

The common checker entry point now resets the failure count for each file. `TestCheckCountsFailuresPerInput` alternates valid and invalid properties across all three language versions using one configuration.

## Bounded checking reported success after initialization failed

**Fixed.** With `export action initialize = { assert false }`, a true invariant, and `attribute method = bmc[2]`, the native checker printed `BOUNDED` and `OK` and exited successfully. Python Ivy stopped at the failed initializer. The web checker also labeled a BMC initialization error `pass`. BMC returned a diagnostic string, and both callers interpreted the absence of a counterexample trace as success.

BMC now returns the execution error to both callers. `TestCheckBMCRejectsFailedInitialize` checks the underlying action failure, and `TestBoundedRunCheckReportsInitializeError` checks the browser verdict. The rebuilt CLI exits with status 1 on the failing input and still accepts the bounded-check fixture.

## The solver silently skipped obligations it could not translate

**Fixed.** GoIvy printed `OK` for `invariant globally p` even though its first-order solver could not translate that invariant. Python Ivy stopped during translation. The Go solver also ignored translation errors in assumptions. Both incremental and non-incremental modes continued to the next obligation without reporting an error.

The solver now returns the translation error, and the checker reports it to the caller. `TestSolverRejectsUntranslatableFinalConditions` covers assumptions and assertions in both modes. `TestCheckRejectsUntranslatableInvariant` checks the verdict on the full Ivy input.

## Trace-based checking reported success on solver errors

**Fixed.** With `attribute method = bmc[2]`, the checker printed a solver translation error for `invariant globally p` followed by `BOUNDED` and `OK`. Python Ivy stopped at the translation error. Both bounded and concrete checking in the browser also returned `pass`. The trace builder returned the same nil trace for a solver error as for an unsatisfiable counterexample query.

Trace checking now propagates solver and model reconstruction errors. `TestBMCRejectsUntranslatableInvariant` checks the bounded CLI path, and `TestRunCheckReportsUntranslatableInvariant` checks both browser modes. With the same invariant, the rebuilt CLI identifies the error at depth zero and exits with status 1.

## The parser accepted temporal operators in state formulas

**Fixed.** An ordinary property with `globally p`, an axiom with `eventually p`, and an action asserting `globally p` all parsed successfully. Python Ivy reports a located error for each declaration in source order in Ivy 1.6, 1.7 and 1.8. GoIvy only printed warnings and passed the formulas to the compiler.

The shared parser check records errors for the current input, including nested declarations. `TestParserRejectsTemporalOperatorsInStateFormulas` covers all three versions and valid inputs on the same configuration. `TestParserCollectsNestedAndTopLevelDiagnostics` checks ordering with a duplicate declaration. The native checker matched Python’s three diagnostic lines and exit status in all three versions.

## The browser skipped bounded assertion checks without invariants

**Fixed.** A file containing only `export action step = { assert false }` received a bounded `pass` in the browser without contacting the solver. Both Python Ivy and the native Go checker found an assertion failure. The browser returned early whenever the conjecture list was empty.

The bounded checker now runs when actions or initializers need checking. `TestBoundedRunCheckChecksAssertionsWithoutInvariants` verifies a failing assertion, a passing assertion and a program with no obligations that still avoids a solver call.

## Bounded assertion failures reported one transition too few

**Fixed.** An assertion that first fails on the first call to `step` was reported at depth zero. When the first call established the failure condition for the second call, GoIvy reported depth one. Python Ivy reported depths one and two respectively. The counterexample trace already contained the failing step.

The BMC result and its diagnostic now count the failing transition. `TestBMCReportsAssertionDepthAfterTheStep` checks both depths and the presence of the trace.

## Direct state checks discarded assumptions and printed two verdicts

**Fixed.** Calling `CheckFcsInState` to assume `p` and then check `p` failed. The checker skipped the assumption and queried each obligation independently. An unconstrained `p` printed both `FAIL` and `PASS` because the checker invoked a second verdict callback after the solver had already reported the result.

The direct check now passes its ordered conditions to the solver in one call, as the history-based check does. `TestCheckFcsWithoutHistoryPreservesAssumptionsAndVerdicts` verifies the returned result, the failure count and the printed verdict with and without the assumption.

## Axiom triggers matched different constants and equality sorts

**Fixed.** The trigger `r(X,a)` fired on `r(b,c)`, and an equality trigger on sort `item` fired on an equality between terms of sort `other`. Python Ivy produced no instances for either input. GoIvy treated fixed constants as interchangeable leaves and omitted the operand-sort check before matching equalities.

Matching now compares application heads and equality operand sorts before binding variables. `TestAutoInstRequiresMatchingTriggerSymbolsAndSorts` exercises both rejected matches and their accepted counterparts through axiom instantiation.

## Axiom instantiation discarded typed formulas with the same display text

**Fixed.** Two instances both displayed as `c = c`, with `c` belonging to a different uninterpreted sort in each. GoIvy kept only the first because it keyed instances by their pretty-printed string. Python Ivy retained both and suppressed a third occurrence of the first typed formula.

Instantiation now uses the structural formula key. `TestAutoInstDeduplicatesByTypedFormula` verifies that both sorts survive and that a true duplicate retains its first position.

## Parsed axiom triggers disappeared before instantiation

**Fixed.** Python Ivy proves `r(b)` from the explicit axiom `r(X)` with `trigger ax with r(X)`. GoIvy reported a failed property. The tactic kept only terms that were already compiled logic expressions and silently dropped the parser’s application nodes. Malformed triggers reached the solver as well.

The tactic now compiles and sort-checks every term using the goal’s local vocabulary. `TestAutoInstCompilesParsedTriggers` checks a successful proof, an unmatched trigger, an unknown symbol and a wrong-arity application. The native checker agrees with Python on all four outcomes and locates both invalid terms on the proof line.

## Nested proofs lost compilation errors

**Fixed.** A proof containing `if missing {} else {}` reported that its condition could not be converted to a logic node. Within a labeled proof, the checker could report a missing goal instead. Python Ivy reports the unknown symbol at its source location in both cases. Go’s tactic dispatcher discarded errors and returned the uncompiled syntax.

The dispatcher now calls the existing conditional, property and labeled-proof compilers, which propagate the original error. `TestCheckReportsNestedProofCompilationErrors` checks name resolution, sort inference, both conditional branches, a property subproof and a labeled subproof through the checker entry point.

## Bounded checking reported counterexamples that contradicted definitions

**Fixed.** With `relation d`, `definition d = true` and `invariant d`, GoIvy reported a counterexample at depth zero. A predicate defined as `d(X) = X = X` produced the same failure. Python Ivy returned `BOUNDED` and `OK` for both. The trace checker skipped the background theory whenever its formula list was empty, even when its separate definition list constrained the queried symbol.

The counterexample query now includes theories containing definitions and retains the fast path for empty theories. `TestBMCIncludesDefinitionsInBackgroundTheory` checks both valid invariants and verifies that defining `d` as false still produces a counterexample.

## The browser’s concrete initial-state check used an exported action instead

**Fixed.** An initializer set `p` to false, an exported action set it to true, and concrete checking reported that the invariant `p` held. Reversing the assignments produced a spurious failure. The browser assumed the conjectures in a pre-state and executed an environment step, bypassing the initializer.

Concrete checking now builds the initialized analysis-graph state once and checks each conjecture there. `TestConcreteRunCheckUsesInitializedState` covers both verdicts and verifies the label and formula reported for the failing invariant.

## Source compilation returned success after isolate construction failed

**Fixed.** Requesting an undefined isolate, or naming a missing component in an isolate’s `with` clause, returned a compiled module. The compiler discarded the isolate error and promoted the module’s properties to axioms. A property of `false` therefore became a background assumption. Python stops at the isolate error.

Source compilation now returns the original error before promoting properties or updating the theory. `TestSourceStringPropagatesIsolateErrors` checks both invalid inputs and the axiom list. The existing isolate-preservation fixture now declares its object, and the completeness and error-ordering tests explicitly load the module before isolate creation.

The browser regression `TestWebUILoadOrdLiveUsesPreloadedStandardLibrary` also exercises the real `ord_live.ivy` example. Its standard-library isolate `index.iso` loads successfully. For `cf_live`, both Python and Go report a call with a visible effect on `rfn.abs.lastq` at line 1958.

## Refining an isolate’s types changed its siblings’ signatures

**Fixed.** Refining `source` to `target` in a copied module also changed the sort of `x` and the overload of `<` in the original module and another copy. Signature copies share symbol entries, and type refinement modified those entries in place. Python builds replacement entries in the signature being refined.

Refinement now replaces changed entries and their overload lists in the current signature. `TestCanonizeTypesKeepsOtherIsolateSignatures` checks the ordinary symbol and overloaded relation in all three modules.

## Type refinement retained obsolete interpretations and reordered declarations

**Fixed.** Implementing `source` with `target` left an interpretation for the removed sort and moved `target` ahead of another sort declared earlier. Go rebuilt the sort table by inserting each replacement under its own name. Python removes implemented names from the sort and interpretation tables and preserves the order of the remaining declarations.

`TestCanonizeTypesRemovesImplementedSortInterpretations` checks both tables after refinement, including a surviving native interpretation. The compiler now deletes the implemented names and updates the surviving entries in place.

## Explicit native interpretations accepted unsupported operators

**Fixed.** Go accepted `interpret f -> bfe[0][1]` and `interpret f -> bvadd`, which the native lookup tables could not execute. It also rejected the recognized array operators `arrsel` and `arrupd`. Python validates explicit interpretations against its native relation and function names.

The compiler now recognizes the same operator names. `TestCompileExplicitNativeOperators` checks seven declarations, including the source location for each rejection. Ordinary bit-field expressions still use the separate built-in expression path.

## Native arrays rejected named index and value sorts

**Fixed.** Go rejected `interpret mem -> arr[idx][val]` when `idx` and `val` were declared bit-vector types. It parsed the two sort names as integer parameters, so checking stopped before the array operations reached Z3.

Native sort recognition now uses the array sort parser. `TestCheckNamedNativeArraySorts` checks a read after a write and a read from an unconstrained array. Go and Python prove the first property and find a counterexample to the second.

## The checker accepted incompatible native operator signatures

**Fixed.** Go reported `OK` for an Ivy invariant using an addition declared to return eight bits from two-bit operands. The backend computed a two-bit value. Isolate construction checked only the sort names and treated errors as warnings. The separate compatibility check also compared only the kind of each sort, so two bit vectors of different widths appeared equal.

Isolate construction now invokes each explicitly interpreted operator with typed arguments and requires its actual result sort to equal the declared range. The first error stops checking. Modules with only sort interpretations skip solver creation for this check. `TestIsolateValidatesNativeOperatorSignatures` covers valid addition and unary minus, mismatched widths, abstract sorts, argument count, and function versus relation lookup. The native and classic Z3 backends pass the regression, and Python and Go emit matching domain and range trace events.

## Rewriting a conditional erased its result sort

**Fixed.** Quantifier normalization and second-order substitution rebuilt typed conditionals with a nil sort. A predicate expecting an unrelated type then accepted the rewritten conditional. Cloning with new branches could also retain the old type, and solver translation and model-checking transformations could create conditionals with no type.

Rebuilt conditionals now cache the sort of their new then-branch, as Python does. Sort lookup stays constant-time for nested conditionals. `TestIteSortAfterRewriting` exercises the invalid application, branch replacement, and the Boolean constraint introduced by conditional elimination. `TestZ3ConditionalRetainsOperandSort` checks a conditional translated back from the solver.

## Real division of literals used integer arithmetic

**Fixed.** With `interpret t -> real`, Go proved `(1:t) / (2:t) = (0:t)` and rejected `(1:t) / (2:t) > (0:t)`. Both numeral translation paths constructed integer solver values for real literals, so the solver performed integer division. Python gives the opposite verdicts.

The solver and translator now share numeral conversion and construct the value in its declared solver sort. `TestRealNumeralsUseRealDivision` checks both properties over reals and integers and inspects the resulting sort through the direct solver API.

## Invalid native numerals became unconstrained constants

**Fixed.** The checker reported `OK` for `(0xfz:t) = (0xfz:t)` over integers and for the analogous expression with `0b2` over bit vectors. The numeral parser returned an error and no solver term. Translation ignored the error and created an ordinary constant, so the malformed expression became a provable equality.

Term translation now propagates conversion errors. `TestCheckerReportsMalformedNativeNumerals` checks both errors, a valid hexadecimal integer, and the same spelling in an uninterpreted sort where Python permits it.

## Numeric literals were limited to signed 64-bit values

**Fixed.** Go could not represent the integer `18446744073709551616` or the maximum unsigned 128-bit word. It consequently failed valid claims about integer ordering and bit-vector wraparound. Ivy integers have arbitrary precision, and bit-vector literals are reduced to their declared width.

Literals that fit a signed machine word keep the existing fast path. Larger literals use arbitrary-precision parsing and pass their exact decimal values to the solver. `TestCheckWideNativeNumerals` uses a fixed seed to check 129-bit values across three bases and their 128-bit residues, plus real division and a false integer equality. The native backends and the WebAssembly checker also passed direct large-literal checks.

## Private translators fetched native sorts from a different solver context

**Fixed.** Both a fresh translator and an interpolation translator returned a three-bit sort owned by the parent solver’s context. Native operator lookup also used the parent’s context. Combining those handles with local formulas violated the solver API’s context-ownership requirement.

Each translator now binds native lookup to its own cache and context. Binary interpolation uses that same binding for clause translation. `TestPrivateTranslatorsOwnNativeSortsAndOperations` checks handle ownership before proving three-bit wraparound in each context. Both native backends pass.

## Range arithmetic and quantifiers used incorrect bounds

**Fixed.** Over the range from 9223372036854775808 through 9223372036854775811, Go proved that adding the minimum to itself yielded 9223372036854775807. It also proved that a value below the minimum existed. Range arithmetic truncated the bounds to signed 64-bit values, and quantifiers discarded bounds that failed conversion. For a parameterized upper bound such as `{0..hi}`, arithmetic substituted zero for `hi`.

Arithmetic, literals, and quantifier guards now use the exact integer limits and preserve the compiled expression for a symbolic maximum. An invalid bound stops checking even when it occurs only in an implicit type constraint. `TestCheckerUsesDeclaredRangeBounds` covers wide, hexadecimal, quoted, symbolic, and malformed bounds with both successful and failing properties.

## Quoted literals lost their native values

**Fixed.** Go failed to prove that `"cat"` and `"dog"` differ in a `strlit` sort, or that `"0"` equals zero in an integer sort. Term translation recognized only names starting with a digit and sent quoted literals to the solver as unconstrained constants.

Term translation now uses the same literal classifier as the Ivy logic layer. `TestCheckerInterpretsQuotedLiteralsInTheirSort` checks strings, integers, bit vectors, and an uninterpreted sort in which the two names can denote the same value. Both native backends and the WebAssembly checker distinguish the concrete strings.

## Unprefixed integer literals were silently read as octal

**Fixed.** Go proved `(010:t) = (8:t)` over integers. Python Ivy rejects `010` as malformed and accepts `0o10` for octal eight. The Go parser also rejected valid quoted integer spellings with surrounding whitespace or Unicode decimal digits.

Integer conversion now follows Ivy’s base-prefix rules for both machine-sized and arbitrary-precision values. Zero spellings such as `0_0` remain valid. `TestCheckerNativeIntegerLiteralSyntax` exercises positive and negative cases for both integers and bit vectors.

## Counterexample values became unrelated symbols when reused

**Fixed.** A failed assertion about an eight-bit variable showed `x = #xff` in the Go trace. Python showed `x = 255`. Go copied the SMT display spelling into the Ivy model. Translating the extracted value back produced an unconstrained symbol, so the solver could no longer establish that it equaled 255. Negative integers suffered the same problem with spellings such as `(- 7)`.

Model extraction now reads exact numeral values from the solver. `TestHerbrandNumericValuesRoundTrip` constrains an integer, an eight-bit word, and a 128-bit word, then proves that the extracted values equal the originals. It also checks the reported model universes. The WebAssembly checker displayed `x = 255` for the failed assertion.

## Reversing a join selected an impossible predecessor

**Fixed.** Given a goal `p & ~q`, the interpreter picked a predecessor satisfying `p -> q` even when a compatible predecessor followed it. The browser’s PDR step likewise selected a branch requiring `p` for the goal `~p`. Both paths looked only for a syntactically false clause and returned contradictory conjunctions as reachable branches.

Both entry points now check the joint constraints with the solver, preserve predecessor order, and attempt interpolation when every branch is excluded. `TestReverseJoinUsesCompatiblePredecessor` covers one compatible predecessor and none. `TestReverseJoinSelectsReachablePDRBranch` checks the browser’s selected graph node.

## The checker accepted nonexistent native sort names

**Fixed.** A specification declaring `interpret t -> bv` passed checking with `(0:t) = (0:t)`. The compiler accepted the bare name, but the solver silently treated the type as abstract. The same problem affected bare `strbv`, `intbv`, and the unsupported `array` spelling. Go also rejected the valid interpretation `intbv[tag][4]` because it expected every parameter to be an integer.

Native sort recognition now requires the bracketed bit-vector forms and recognizes Ivy’s named array syntax. `TestCheckNativeSortNames` checks the source location for five invalid declarations and proves four-bit wraparound with a tagged interpretation.

## Invalid native sort parameters became abstract types

**Fixed.** Go reported `OK` for `property x = x` when the type of `x` was interpreted as `arr[missing][bool]` or `bv[2][3]`. Array construction invented a sort for the undeclared name. Bit-vector lookup discarded the width conversion error and constructed an abstract sort. Python accepts the unused declaration and reports an error when the property uses it.

Array construction now resolves both component names in the Ivy signature, and native sort lookup propagates invalid width and component errors. `TestCheckErrorsInNativeSortResolution` checks both array positions and three bit-vector families. It also checks the valid decimal width `0_8` by proving eight-bit wraparound.

## A failed quantifier changed later variable bindings

**Fixed.** Translating a quantifier with raw binder names temporarily replaced the solver constant for `X:word` with `X`. When translation of the second binder failed, that replacement stayed in the shared cache. Translating the ordinary variable again returned the wrong symbol.

The translator now restores temporary bindings in reverse order on every exit. `TestRawQuantifierRestoresVariableNamesAfterError` verifies that the first variable regains its ordinary name whether it was already cached or first encountered inside the failed quantifier.

## Bit-vector cardinality disagreed with the solver

**Fixed.** `SortCard` returned two values for `intbv[1][13][2]`, an interpretation used by the QUIC examples. Its solver representation is two bits wide and has four values. The cardinality calculation used the first parameter as the width. It also reported zero values for a 128-bit sort after a machine-integer overflow.

Cardinality now uses the same width conversion as the solver and reports `-1` when the exact count exceeds the API’s integer range. `TestSortCardUsesTheSolverBitWidth` covers the QUIC interpretation, tagged and underscore-separated widths, and unrepresentable counts.

## Trace formatting hid counterexample facts involving large numbers

**Fixed.** The trace formatter treated `18446744073709551616 < 18446744073709551617` as false and suppressed a model equation that disagreed with the numerical ordering. It also considered the two distinct integers equal. Both conversions had overflowed to the largest machine integer.

Trace reduction compares normalized decimal digits directly for ordering and equality. Successor tests use arbitrary precision when required. `TestTraceReducesWideNumericalComparisons` checks the three operations and verifies that the disagreeing model equation stays visible.

## Diagram translation failures were reported as vacuous goals

**Fixed.** Asking for model facts or a diagram of an integer equation containing `0xfz` returned an empty result with no error. The browser reported a vacuous goal and backtracked. The diagram tactic claimed success without pushing a goal. A malformed implied constraint also disappeared during diagram generation.

Model extraction now propagates translation errors and inconclusive solver results through the proof tactics and browser. `TestModelExtractionReportsTranslationErrors` checks the model, diagram, implied constraint, and tactic paths alongside a genuinely unsatisfiable control. `TestPDRDiagramReportsInvalidGoal` checks the browser outcome.

## Local graph safety skipped failing action assertions

**Fixed.** On an unconstrained predecessor, a graph action containing `assert p` was marked safe. Python returned a counterexample. Go returned early when there were no state assertions. Adding a trivial state assertion still left the bug visible because Go looked up the action body by its generic operation name and discarded the lookup error.

Local safety now evaluates the recorded action on its predecessor, including when it is an anonymous action object. Evaluation errors reach the browser. `TestArtCheckSafetyChecksActionAssertions` checks both false-safe cases, a predecessor that implies `p`, and explicitly disabled precondition checking.

## Bounded graph safety omitted the final action’s failure path

**Fixed.** A graph ending in `assert p` reported bounded safety even when the selected path allowed `p` to be false. Go checked only the graph’s state assertions and returned immediately if there were none. Python produced a three-state counterexample for the two-step path.

The bounded graph check now uses the same failure transition as the command-line checker and applies the requested history bound. `TestArtBoundedSafetyChecksLastActionOnPath` verifies the counterexample length at bounds zero, one, and two. A second path assumes `p` before abstracting its intermediate state. The counterexample disappears when the bound includes that assumption, matching Python.

## An invalid state assertion disappeared during compilation

**Fixed.** For Ivy 1.6 source containing `assert checkpoint -> missing`, `goivy_check` exited successfully and printed `OK`. Python reported an unknown symbol on the assertion line. Go logged the compilation error internally and continued with the assertion omitted.

The compiler now returns the error with the assertion’s source location. `TestCheckerReportsInvalidStateAssertion` exercises the checker entry point with both an undeclared name and a declared relation.

## Compiled state assertions lost their target state

**Fixed.** Ivy 1.6’s `assert checkpoint -> p` compiled with an empty label. Local safety consequently marked an unconstrained `checkpoint` state safe. Bounded safety applied the assertion even at a different state. Python preserves `checkpoint`, finds the local failure there, and accepts the unrelated state.

The compiler now retains the parser’s label atom. Local checking and assertion collection resolve it by name, and bounded checking skips assertions for other states. `TestGraphSafetyMatchesCompiledStateAssertionLabel` compiles the source and checks both state labels.

## Invalid checker attributes were silently accepted

**Fixed.** A misspelled `attribute chek = true`, a `check` attribute on a nonexistent owner, and `attribute complete = bogus` all produced `OK`. Python rejects each declaration at its source line. Go stored arbitrary attributes without consulting its tables of supported attributes and logics.

The shared compiler now checks the owner, attribute name, and requested completeness logic before registering the declaration. `TestCheckerValidatesAttributeDeclarations` checks the errors and valid module, action, relation, and type attributes across Ivy 1.6, 1.7, and 1.8.

## Native templates accepted undeclared symbol references

**Fixed.** A native definition or action could reference an undeclared Ivy symbol inside a quoted template field and still compile successfully. Definitions kept the uncompiled field. Actions substituted a new constant named `native_arg`. Python rejected the reference during compilation.

Both forms now use the same field-resolution rule and propagate compilation errors. `TestCompilerRejectsUnresolvedNativeTemplateReferences` covers the two source forms, a valid reference to a declared unary relation, and an unquoted native name.

## Graph histories lost native type interpretations

**Fixed.** The graph’s bounded checker and the interpreter’s history solver each produced a model for `0 = 1` on a one-bit vector. Both created histories without the owning module, so the solver saw an abstract type on which the two named constants could coincide.

Graph construction, interpreter histories, and action decomposition now retain the module when creating a history. `TestHistoryUsesModuleSortInterpretations` checks that both entry points reject one-bit `0 = 1` and find a model for the wraparound equality `0 = 2`.

## Native template errors pointed to the start of the block

**Fixed.** An undeclared symbol on line six of a multiline native template produced a diagnostic on line three. The shared parser created its field references without source locations, so the compiler could only identify the enclosing declaration.

The version-specific grammars now pass the token location to the shared parser, which records the line of each reference. `TestNativeTemplateFieldLocations` checks two fields across all three language versions and the source line in the checker diagnostic. The 26 parser trace events for a valid two-field template matched Python and the prior Go parser.

## Bare unary relations were accepted as native arguments

**Fixed.** Given `relation indexed(X:t)`, Go accepted the unquoted native argument `indexed` without an argument in both native definitions and actions. Python reported a unary relation applied to zero arguments. In an ordinary property, Go let the same bare reference reach an unrelated higher-order sort error.

Zero-argument application now uses the logic symbol’s ordinary call operation, which enforces its arity. `TestCheckerRejectsMissingFunctionArguments` checks both native forms, an ordinary property, and the correctly applied relation.

## Unterminated native field references passed parsing

**Fixed.** An unmatched backtick inside a closed native block caused Go to consume the remainder as a field name. Native declarations, actions, and types could then pass checking. Python reported an unterminated back-quote at the opening line of the block.

The shared parser now records that syntax error before compilation. `TestParserRejectsUnterminatedNativeField` checks paired and unpaired delimiters in native declarations, actions, types, and expressions under Ivy 1.6, 1.7, and 1.8.

## Action execution mistook a solver error for a safe precondition

**Fixed.** A graph action asserting a comparison with the malformed integer `0xfz` executed successfully with precondition checks enabled. Rechecking the edge also reported it safe. The transition composer discarded the solver’s translation error and continued because it had received no counterexample model.

Checked execution now returns that error before adding a successor. `TestGraphActionPreconditionReportsSolverError` also builds an unchecked edge and verifies that local safety returns the diagnostic when asked to check it.

## UPDR omitted the body of a compiled export

**Fixed.** In Ivy 1.7, an initializer set `p := true` and an exported action set `p := false`. Python's checker found the invariant violation. A one-step search over Go's UPDR action found no violation. The tactic looked up the source name `step` after isolate compilation had installed its public body under `ext:step`.

The proof tactics now take their branches from the compiled isolate's public actions. Before isolate construction they use the explicit export declarations. An unavailable body produces a diagnostic. `TestTacticChoiceIncludesCompiledExport` checks reachability for both assignments and the diagnostic for a missing body.

## UPDR could not recognize a reachable initial frame

**Fixed.** A one-step invariant violation exhausted UPDR's goal budget. Executing an action copied the predecessor when converting the result back from the interpreter. The tactic walked to a detached copy of its initial frame. Reconstructing the full bounded-model-checking witness could also panic while looking for an action named `init` on that copied history.

State conversion now reuses the original predecessor for action steps and initialization. `TestUPDRTracksExportBackToInitialFrame` checks that the tactic reaches the initial frame and that the witness contains initialization followed by the violating export.

## Boolean model diagrams admitted the opposite truth value

**Fixed.** The diagram for `~p` printed as `p = false`, yet the solver could satisfy that diagram with `p` true. Extraction had created a free Boolean symbol named `false`. The same error affected positive facts and Boolean arguments of relations. UPDR consequently reported a counterexample for a program whose initializer and only export both set `p := true`.

Model facts now use Ivy's Boolean truth literals when reconstructing constants and ground relation arguments. `TestModelDiagramEntailsBooleanValues` checks the logical meaning of each diagram. `TestUPDRProvesPreservedBoolean` checks the full proof. Python's diagrams and checker agree on these cases.

## UPDR proved an invariant that initialization violated

**Fixed.** With `p := false` during initialization and an export that always repaired `p`, UPDR returned a proof of `invariant p` after constructing three frames. It first queried the bad states after an export. Python's checker failed the initialization obligation and passed the action-preservation obligation.

Both UPDR entry points now check the initial frame, background theory, and bad-state condition together before extending the graph. They distinguish an initial counterexample from a solver error. `TestUPDRDetectsViolationBeforeFirstExport` and `TestInteractiveUpdrReportsUnsafeInitialState` verify that the failure is reported at depth zero.

## Exploring one action could make UPDR prove an unsafe system

**Fixed.** A model started with `p` true and exported `idle` and `clear`. After a user explored `idle`, UPDR returned a proof of `invariant p` because the explored successor was covered by the initial state. That edge represented only `idle`. The other export set `p := false`.

UPDR now tracks the frames it builds from the full public action choice and uses those frames for coverage and propagation. `TestUPDRChecksAllActionsAfterGraphExploration` verifies that the original edge remains in the graph and that UPDR finds the counterexample through `clear`.

## A counterexample contaminated a later UPDR proof

**Fixed.** After finding a counterexample to `p`, running UPDR on the same tactics context reported a counterexample to `q`. The initializer established both properties and the only action cleared `p`. The second proof processed a pending goal from the first run.

UPDR now processes only the goals it pushes during its own run. `TestUPDRCanCheckAnotherPropertyAfterCounterexample` checks both results and verifies that the earlier counterexample goal remains available for inspection.

## A system with no public actions acquired an executable step

**Fixed.** The UPDR action for an Ivy 1.7 module containing only a private action let the environment take an identity step. Go substituted an empty sequence when the public action choice was empty. In Python, the empty choice has no successor.

The tactic now builds the choice for every branch count. `TestTacticChoiceWithoutExplicitExports` checks that the private-only module has no successor and that an Ivy 1.6 action made public by compatibility rules can still execute.

## Bounded counterexample states lost their concrete clauses

**Fixed.** Starting with `p` true and executing `p := false` yielded a two-state counterexample with no clauses at either step. Reading the post-state value after looking up the edge could return the action's transition relation. Python installs each model valuation on the copied state independently of its cached action update.

Graph states now expose their current clauses as the state value, and bounded checking installs each reconstructed value through the state setter. `TestArtBMCWitnessHasConcreteStateValues` checks that the initial state entails `p`, the successor entails `~p`, and the copied edge still modifies `p`.

## UPDR repeatedly reversed an unreachable indexed goal

**Fixed.** An initializer established `flag(X)` for every node, and the only action assigned `flag(n) := flag(n)`. UPDR exhausted its goal budget. The interpolation engine rejected a rewrite rule, and Go treated the missing interpolant as evidence that the bad diagram might have a predecessor. It kept revisiting the same diagram.

The tactic now checks the diagram against the forward image. For an unsatisfiable pair it can generalize the unsatisfiable core, verify that the forward image entails the learned fact, and verify that the fact excludes the diagram. It falls back to binary interpolation if needed and reports solver errors. `TestUPDRChecksIndexedAssignments` checks both the identity update and a reachable violation. The older indexed-initializer regression now requires a proof.

## Core generalization conflated model constants of different sorts

**Fixed.** For the ground fact `link(0:client, 0:server)`, Go collected just one argument named `0` and also counted the relation head as a constant. Its learned exclusion applied only to server `0`. Python collected both typed arguments and generalized the exclusion to every client and server.

Formula and clause constant collection now share the argument traversal and deduplicate by typed identity. `TestCoreGeneralizationDistinguishesSameNamedConstantsBySort` checks collection order and verifies the learned fact by solver implication.

## Successive public calls shared the same action arguments

**Fixed.** With two nodes and an exported action `touch(n)` that sets `seen(n)`, the transition relation used by UPDR could never reach a state in which both nodes had been seen. It left the formal parameter free across action invocations. Python bounded checking found the path `touch(a)`, `touch(b)` at depth two.

The tactic now uses the environment action to bind each branch's arguments and return values at the call boundary. `TestTacticChoiceAllowsDifferentArgumentsOnSuccessiveCalls` checks that reaching both nodes takes two transitions. The client/server browser proof also derives its semaphore invariant with the corrected transition relation.

## A decoded interpolant let UPDR prove a reachable violation

**Fixed.** The binary interpolant between `seen(a)` and `~seen(a)` printed as `seen(a)`, but its argument had a fresh uninterpreted sort in place of the original enumeration. The left input did not imply the decoded fact and the right input was consistent with it. UPDR used a similarly mistyped fact to report that no execution could touch both enumeration values, even though bounded checking reached that state in two calls.

The interpolation translator now retains the original enumeration and uses its reverse sort map to decode declarations, arguments and bound variables. `TestBinaryInterpolantPreservesEnumeration` checks both solver obligations. The successive-call regression also runs UPDR and requires it to find the counterexample.

## The browser reported PDR counterexamples as checker errors

**Fixed.** The PDR check returned an error status for both an invariant violated by initialization and one violated by an exported step. The tactic had found a counterexample in each case, but the browser treated its diagnostic as a checker failure.

UPDR now identifies a counterexample with a distinct Go error value. The browser reports the invariant as failed and displays the tactic's explanation. `TestPDRCheckReportsViolatedInvariant` covers both paths, and the client/server browser test requires a passing proof.

## Asking for a diagram of inconsistent clauses searched forever

**Fixed.** With an abstract sort `node`, asking for a model diagram of `a = b` and `a ~= b` exhausted the test timeout. After each unsatisfiable cardinality bound, the model finder increased the bound and retried the same contradiction.

If the singleton attempt fails, the model finder now checks the original constraints once without a size bound. An inconsistent query returns no diagram. A satisfiable query continues the search for the smallest model. `TestModelDiagramTerminatesOnInconsistentAbstractSort` also checks that two unequal constants still yield a two-element universe.

## UPDR returned a proof with unresolved enumeration goals

**Fixed.** An initializer set every entry of `seen` to true and the only export did nothing. UPDR reported success for `seen(a)` while leaving two goals for `~seen(a)` on its stack. The refutation check used a separate solver without the module's enumeration or integer interpretations. It also treated `0 = 1` as a possible integer assignment.

Refutation now checks the state, axioms and goal using the module solver. It preserves existential witnesses for open goals and propagates solver errors to the proof loop. A missing diagram for a satisfiable obligation stops the proof. `TestUPDRDischargesImpossibleEnumerationGoal` checks that a successful proof empties its stack. `TestRefutedGoalUsesIntegerInterpretation` checks integer equality, an open goal with a witness and a translation error.

## An action assertion counterexample lost its concrete transition

**Fixed.** Checking a graph edge containing `assert p` returned a counterexample with an empty trace. The transition code had extracted both model valuations, but the interpreter forwarded an unused legacy trace field. Python forwards the pre-state and post-state valuations from the failed action.

The interpreter now carries both valuations into the graph counterexample. `TestGraphActionFailureHasConcreteTransition` checks that both exist and entail `~p` for the failing assertion.

## An action counterexample pointed outside its analysis graph

**Fixed.** A failing action executed from graph state 0 returned a counterexample whose predecessor had ID -1. Translating the interpreter error back into graph data created a copy of the original predecessor. Python returns the graph node where the action failed.

Local safety checking now reuses the graph states it converted when translating a failure back. The action counterexample regression checks that its predecessor is the original graph node.

## Model filtering accepted an untranslated negative fact

**Fixed.** The redundancy filter returned a diagram containing `~(0xfz = 0)` in an integer interpretation without reporting the invalid numeral. It had skipped the failing translation and queried a solver assumption with no associated formula. Python translates each negative fact before checking redundancy.

The filter now returns the translation error. `TestModelExtractionReportsTranslationErrors` exercises the negative-fact path alongside the other model and diagram entry points.

## Bounded graph safety required every assignment to violate an assertion

**Fixed.** Given `assert checkpoint -> p(X)` and a state with `p(a)` and `~p(b)`, bounded checking declared the state safe. It negated the open formula before closing its variables and searched for a state satisfying `forall X. ~p(X)`. Local checking and Python's solver both identified the violation at `b`.

Bounded safety now closes the assertion before negating it. `TestBoundedSafetyFindsOneViolatingAssignment` checks the mixed state and a control in which both nodes satisfy the assertion.

## Expressions compiled after loading a module used the wrong Ivy version

**Fixed.** An Ivy 1.6 module could declare an individual named `require`, but the same compiler rejected it in a subsequent term or formula. An Ivy 1.8 module similarly lost its bit-extraction syntax. Both convenience methods unconditionally parsed the new text as Ivy 1.7.

The compiler now reads the version from its module configuration when compiling expression text. `TestCompilerParsesExpressionsInModuleLanguageVersion` exercises terms and formulas for Ivy 1.6, 1.7 and 1.8 in the same process.

## Browser graph BMC rejected declared predicates as error conditions

**Fixed.** In a module where `seen(a)` holds and `seen(b)` is false, the graph BMC command rejected both queries before checking reachability. It parsed the text and tried to treat the syntax tree as a solver expression.

Both browser entry points now compile the condition against the graph's module and require a Boolean result. `TestArgBMCCompilesTypedErrorConditions` checks both reachability answers and verifies that unknown predicates and non-Boolean terms produce errors.

## Starting an interpreter history discarded parts of its initial state

**Fixed.** Starting a history with a defined predicate flattened its definition into an ordinary formula and lost the trace annotation. The same conversion silently accepted a transition or a possible action failure as an initial state. Python's history constructor retains the original clauses and checks both parts of its pure-state requirement.

Interpreter histories now use the state value directly. The history constructor checks for a failure condition and the state conversion only allocates defaults for omitted clauses. `TestInterpreterHistoryKeepsInitialClauses` and `TestInterpreterHistoryRequiresPureInitialState` exercise the preserved data and both invalid inputs.

## A negative BMC bound produced a spurious counterexample

**Fixed.** A graph started in `p`, took a step that changed nothing, and had an abstract final state of `true`. BMC reported `~p` reachable with bound -1. It checked only the final state, then copied the entire path into the counterexample.

History construction now follows predecessors until the bound reaches zero, matching Python and the graph's path-copying code. `TestGraphBMCNegativeBoundFollowsPredecessors` checks the negative and unbounded cases against the intentionally different zero-step result.

## Interpreter conjecture checking skipped invariants declared in Ivy

**Fixed.** With a compiled module declaring `invariant p`, the interpreter's `CheckConjectures` accepted a state satisfying `~p`. It looked exclusively for conjectures installed by an interactive command. Python reads the module's declared conjectures when constructing the obligations for a state.

Interpreter states now read the module declarations unless an interactive caller has explicitly set the conjectures. `TestInterpreterChecksDeclaredModuleConjectures` checks a failing and a passing state, followed by an explicit clear shared across those states.

## Batch solver checks panicked on assertions containing definitions

**Fixed.** Given `d = p` as a clause definition and `p` as a premise, both the batch implication checker and the assume/assert sequence checker panicked before checking `d`. They used a negation helper that rejects all definitions. Python accepts the definition, proves `d`, and rejects `~d`.

Both operations now use the same dual-clause construction as Python. `TestSolverChecksAssertionsWithDefinitions` checks the positive and negative obligations through both solver entry points.

## Interpreter conjecture checks allowed negative natural numbers

**Fixed.** For a natural-number individual `n`, the interpreter marked both `~(n < 0)` and `n = 0` undecided. It tested implications through a raw translator that omitted the type constraint on `n` and built a fresh solver context per conjecture.

The interpreter now uses the module's clause translation for the shared premise and each negated conjecture. It checks each obligation independently on one solver. `TestUndecidedConjecturesRespectNaturalSortBounds` verifies that only `n = 0` remains undecided.

## Direct solver queries admitted values outside their Ivy sort

**Fixed.** The satisfiability and implication calls exposed by the REPL allowed a natural-number individual to be negative and a `{2..5}` individual to exceed 5. The same errors occurred with free variables. Direct queries translated those values as unconstrained Z3 integers.

The solver now asserts the bounds for referenced symbols and free variables alongside each query. It leaves free variables shared between the premise and conclusion and skips the extra translation when the signature has no bounded sorts. `TestDirectSolverQueriesRespectIvySortBounds` checks valid and impossible assignments through both operations.

## Browser proof commands rejected custom conjectures and properties

**Fixed.** In a module with the axiom `~seen(b)`, trying either `seen(b)` or `~seen(b)` as a custom conjecture or property stopped at a syntax-tree type assertion. Neither command reached the solver. Selecting a conjecture already stored in the module bypassed the faulty path.

Both proof commands now use the module-aware Boolean formula compiler used by graph BMC. `TestBrowserChecksCustomConjecturesAndProperties` verifies that each command finds a counterexample for the first query and recognizes the second as true.

## ABC proved a false invariant after truncating a decimal numeral to zero

**Fixed.** For a four-bit variable initialized to `18446744073709551617`, GoIvy's ABC backend proved `invariant x = 0` and rejected `x = 1`. The decimal scanner overflowed a machine integer and its error was ignored. Python Ivy's ABC run showed `x = 1` immediately after initialization.

The AIG encoder now reads decimal numerals at arbitrary precision, takes the declared number of bits, and reports malformed input. `TestMCChecksWideDecimalInitializer` exercises both verdicts through the checker. `TestEncoderPreservesDecimalBits` covers 65-bit constants, sign extension, malformed numerals, and nullary applications.

## ABC treated distinct 65-bit words as equal

**Fixed.** With `x` initialized to `18446744073709551617`, the checker proved that it equaled `18446744073709551616`. Both operands have their high bit set. Computing the size of the bit-vector domain overflowed, and equality took the branch that groups unused enumeration encodings together. Python ABC reported the unequal values.

The AIG encoder now compares bit-vectors bit for bit. Only enumerations and ranges need the special treatment of unused encodings. `TestMCComparesAllBitsOfWideWords` checks both the unequal and equal cases through ABC.

## ABC counterexamples lost high bits when displaying word values

**Fixed.** A 64-bit all-ones latch appeared as `-1` and a 65-bit latch containing `18446744073709551617` appeared as `1`. The trace decoder accumulated the bits in a signed machine integer. Python reported the full unsigned value.

Wide bit-vector traces now decode into an arbitrary-precision integer. Small words retain the existing fast path. `TestAigerTraceKeepsWideBitVectorValues` checks the decimals returned by the latch-state decoder.

## Malformed BMC method names silently selected a shorter bound

**Fixed.** The checker accepted `bmc[1]junk[3]` and ran a one-step check without the requested unroll parameter. Its method parser stopped at the first character outside a bracketed number and ignored the remainder. Python's subscript parser rejects the malformed name.

BMC now uses the shared integer-subscript parser and validates the method name and parameter count. `TestCheckerRejectsTrailingTextInBMCMethod` exercises three previously accepted suffixes through the isolate checker.

## Computing the encoding width of a large finite sort could loop forever

**Fixed.** A range with a representable cardinality near the machine integer limit hung in the width calculation. Both the MC and Z3 helpers repeatedly doubled an integer, which eventually wrapped to zero. A third helper used a floating-point logarithm and rounded down just above a large power of two.

All three helpers now derive the width from the integer bit length of the largest index. `TestMCWidthOfLargeFiniteRange` and `TestFiniteEncodingWidthsNearMachineLimit` cover the range, solver, and encoder paths at these boundaries.

## ABC rejected finite ranges whose upper bound reached the machine limit

**Fixed.** For a variable in `{0..18446744073709551617}`, GoIvy rejected both an invariant equating it to its initialized value and an invariant equating it to one less. At the largest signed machine integer the width calculation instead returned zero. Python ABC proved the first property and printed the full initialized value in the counterexample for the second.

Range width now comes from the upper bound's bit length. Equality and counterexample decoding use the full bound to map spare bit patterns to the last range value. Small ranges retain machine-integer width and trace decoding. `TestMCChecksWideRangeBounds` checks both verdicts, boundary widths, and a spare encoding.
