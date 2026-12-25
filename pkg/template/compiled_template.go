// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package template

import (
	"fmt"
	"strings"
	"unicode"

	"carvel.dev/ytt/pkg/filepos"
	tplcore "carvel.dev/ytt/pkg/template/core"
	"github.com/k14s/starlark-go/resolve"
	"github.com/k14s/starlark-go/starlark"
	"github.com/k14s/starlark-go/syntax"
)

type (
	// EvaluationCtxDialectName is name of an evaluation dialect
	EvaluationCtxDialectName string
	// EvaluationCtxDialects is a map of evaluation dialect names to their
	// dialects
	EvaluationCtxDialects map[EvaluationCtxDialectName]EvaluationCtxDialect
)

type CompiledTemplate struct {
	name         string
	code         []Line
	instructions *InstructionSet
	nodes        *Nodes
	evalDialects EvaluationCtxDialects
	rootCtx      *EvaluationCtx
	ctxs         []*EvaluationCtx
}

// The Starlark templates used here require these resolver options. They live in
// package-level variables in starlark-go, so they are set once here at init:
// otherwise this causes a data race two templates compile concurrently, which
// happens whenever ytt is embedded as a Go module and more than one render is
// in flight. The values are process-wide by nature and never change, so this is
// the best way to set it
func init() {
	resolve.AllowFloat = true
	resolve.AllowSet = true
	resolve.AllowLambda = true
	resolve.AllowNestedDef = true
	resolve.AllowBitwise = true
	resolve.AllowRecursion = true
	resolve.AllowGlobalReassign = true
}

// NewCompiledTemplate creates a CompiledTemplate containing the generated code,
// InstructionSet, and Nodes needed to template the resulting document.
func NewCompiledTemplate(name string, code []Line,
	instructions *InstructionSet, nodes *Nodes,
	evalDialects EvaluationCtxDialects,
) *CompiledTemplate {
	return &CompiledTemplate{
		name:         name,
		code:         code,
		instructions: instructions,
		nodes:        nodes,
		evalDialects: evalDialects,
	}
}

func (e *CompiledTemplate) Code() []Line { return e.code }

func (e *CompiledTemplate) CodeAtLine(pos *filepos.Position) *Line {
	for i, line := range e.code {
		if i+1 == pos.LineNum() {
			return &line
		}
	}
	return nil
}

func (e *CompiledTemplate) CodeAsString() string {
	result := []string{}
	cont := false
	// triple quote ("""/''') of a string still open at the start of a line
	openQuote := ""
	for _, line := range e.code {
		src := line.Instruction.AsString()
		if !cont && openQuote == "" {
			src = strings.TrimLeftFunc(src, unicode.IsSpace)
		}
		cont = strings.HasSuffix(src, "\\")
		openQuote = openTripleQuote(src, openQuote)
		result = append(result, src)
	}
	// Do not add any unnecessary newlines to match code lines
	return strings.Join(result, "\n")
}

// openTripleQuote returns the triple quote delimiter of the string that is
// still open at the end of line (given the one open at its start), or "".
// shortcut: raw-string prefixes (r"""...""") are not special-cased.
func openTripleQuote(line, open string) string {
	for i := 0; i < len(line); i++ {
		if open != "" {
			i, open = scanTripleQuoted(line, i, open)
			continue
		}
		switch line[i] {
		case '#':
			return ""
		case '"', '\'':
			i, open = scanQuote(line, i)
		default:
		}
	}
	return open
}

// scanQuote handles the quote at line[i]. It returns the index of the last
// byte consumed and the triple quote delimiter it opens, if any.
func scanQuote(line string, i int) (int, string) {
	q := strings.Repeat(line[i:i+1], tripleQuoteLen)
	if strings.HasPrefix(line[i:], q) {
		return i + tripleQuoteLen - 1, q
	}
	return skipOneLineString(line, i), ""
}

// scanTripleQuoted consumes line[i] inside the triple-quoted string delimited
// by open. It returns the index of the last byte consumed and the delimiter
// still open, or "" if the string closes there.
func scanTripleQuoted(line string, i int, open string) (int, string) {
	if line[i] == '\\' {
		return i + 1, open
	}
	if strings.HasPrefix(line[i:], open) {
		return i + len(open) - 1, ""
	}
	return i, open
}

// skipOneLineString returns the index of the quote that closes the one-line
// string starting at line[i], or len(line) if it does not close.
func skipOneLineString(line string, i int) int {
	quote := line[i]
	for i++; i < len(line) && line[i] != quote; i++ {
		if line[i] == '\\' {
			i++
		}
	}
	return i
}

func (e *CompiledTemplate) DebugCodeAsString() string {
	result := []string{"src:  tmpl: code: | srccode"}

	for i, line := range e.code {
		src := ""
		pos := filepos.NewUnknownPosition()

		if line.SourceLine != nil {
			src = line.SourceLine.Content
			pos = line.SourceLine.Position
		}

		result = append(result, fmt.Sprintf("%s: %4d: %s | %s",
			pos.As4DigitString(), i+1, line.Instruction.AsString(), src))
	}

	// Do not add any unnecessary newlines to match code lines
	return strings.Join(result, "\n")
}

// Eval templates a document by executing the compiled code and instructions from a CompiledTemplate.
// `instructionBindings` maps the compiled code and instructions to functions defined on a CompiledTemplate.
func (e *CompiledTemplate) Eval(thread *starlark.Thread, loader CompiledTemplateLoader) (
	starlark.StringDict, any, error,
) {
	globals := make(starlark.StringDict)

	if e.nodes != nil {
		instructionBindings := map[string]tplcore.StarlarkFunc{
			// TODO ProgramAST should get rid of set ctx type calls
			e.instructions.SetCtxType.Name:            e.tplSetCtxType,
			e.instructions.StartCtx.Name:              e.tplStartCtx,
			e.instructions.EndCtx.Name:                e.tplEndCtx,
			e.instructions.StartNodeAnnotation.Name:   e.tplStartNodeAnnotation,
			e.instructions.CollectNodeAnnotation.Name: e.tplCollectNodeAnnotation,
			e.instructions.StartNode.Name:             e.tplStartNode,
			e.instructions.SetNode.Name:               e.tplSetNode,
			e.instructions.SetMapItemKey.Name:         e.tplSetMapItemKey,
		}

		for name, f := range instructionBindings {
			globals[name] = starlark.NewBuiltin(name, tplcore.ErrWrapper(f))
		}
	}

	updatedGlobals, val, err := e.eval(thread, globals)
	if err != nil {
		return nil, nil, NewCompiledTemplateMultiError(err, loader)
	}

	// Since load statement does not allow importing
	// symbols starting with '_'; do not export them, i.e. consider private
	e.hidePrivateGlobals(updatedGlobals)

	return updatedGlobals, val, nil
}

func (e *CompiledTemplate) eval(
	thread *starlark.Thread, globals starlark.StringDict) (
	gs starlark.StringDict, resultVal any, resultErr error,
) {
	// Catch any panics to give a better contextual information
	defer func() {
		if err := recover(); err != nil {
			if typedErr, ok := err.(error); ok {
				resultErr = typedErr
			} else {
				resultErr = fmt.Errorf("(p) %s", err)
			}
		}
	}()

	f, err := syntax.Parse(e.name, e.CodeAsString(), syntax.BlockScanner)
	if err != nil {
		return nil, nil, err
	}

	NewProgramAST(f, e.instructions).InsertTplCtxs()

	prog, err := starlark.FileProgram(f, globals.Has)
	if err != nil {
		return nil, nil, err
	}

	// clear before execution
	e.rootCtx = nil
	e.ctxs = nil

	updatedGlobals, err := prog.Init(thread, globals)
	if err != nil {
		return nil, nil, err
	}

	updatedGlobals.Freeze()

	if len(e.ctxs) > 0 {
		panic("expected all ctxs to end")
	}

	// Plain starlark programs do not have any ctxs
	if e.rootCtx != nil {
		resultVal = e.rootCtx.RootNode()
	}

	return updatedGlobals, resultVal, nil
}

func (e *CompiledTemplate) hidePrivateGlobals(globals starlark.StringDict) {
	var privateKeys []string

	for k := range globals {
		if strings.HasPrefix(k, "_") {
			privateKeys = append(privateKeys, k)
		}
	}

	for _, k := range privateKeys {
		delete(globals, k)
	}
}

func (e *CompiledTemplate) newCtx(ctxType EvaluationCtxDialectName) *EvaluationCtx {
	return &EvaluationCtx{
		nodes:     e.nodes,
		ancestors: e.nodes.Ancestors(),
		dialect:   e.evalDialects[ctxType],

		pendingAnnotations: map[NodeTag]NodeAnnotations{},
		pendingMapItemKeys: map[NodeTag]any{},
	}
}

func (e *CompiledTemplate) tplSetCtxType(
	_ *starlark.Thread, _ *starlark.Builtin,
	_ starlark.Tuple, _ []starlark.Tuple,
) (starlark.Value, error) {
	return starlark.None, nil
}

func (e *CompiledTemplate) tplStartCtx(
	thread *starlark.Thread, _ *starlark.Builtin,
	args starlark.Tuple, _ []starlark.Tuple,
) (starlark.Value, error) {
	ctxType, err := tplcore.NewStarlarkValue(args.Index(0)).AsString()
	if err != nil {
		return starlark.None, err
	}

	e.ctxs = append(e.ctxs, e.newCtx(EvaluationCtxDialectName(ctxType)))

	if len(e.ctxs) == 1 && e.rootCtx == nil {
		e.rootCtx = e.ctxs[0]
	}

	return starlark.None, nil
}

func (e *CompiledTemplate) tplEndCtx(
	thread *starlark.Thread, _ *starlark.Builtin,
	args starlark.Tuple, _ []starlark.Tuple,
) (starlark.Value, error) {
	if len(e.ctxs) == 0 {
		panic("unexpected ctx end")
	}

	var returnVal starlark.Value
	switch args.Len() {
	case 0:
		returnVal = e.ctxs[len(e.ctxs)-1].RootNodeAsStarlarkValue()
	case 1:
		returnVal = args.Index(0)
	default:
		return starlark.None, fmt.Errorf("expected zero or one argument")
	}

	e.ctxs = e.ctxs[:len(e.ctxs)-1]
	return returnVal, nil
}

func (e *CompiledTemplate) tplSetNode(
	thread *starlark.Thread, f *starlark.Builtin,
	args starlark.Tuple, kwargs []starlark.Tuple,
) (starlark.Value, error) {
	return e.ctxs[len(e.ctxs)-1].TplSetNode(thread, f, args, kwargs)
}

func (e *CompiledTemplate) tplSetMapItemKey(
	thread *starlark.Thread, f *starlark.Builtin,
	args starlark.Tuple, kwargs []starlark.Tuple,
) (starlark.Value, error) {
	return e.ctxs[len(e.ctxs)-1].TplSetMapItemKey(thread, f, args, kwargs)
}

func (e *CompiledTemplate) tplStartNodeAnnotation(
	thread *starlark.Thread, f *starlark.Builtin,
	args starlark.Tuple, kwargs []starlark.Tuple,
) (starlark.Value, error) {
	return e.ctxs[len(e.ctxs)-1].TplStartNodeAnnotation(thread, f, args, kwargs)
}

func (e *CompiledTemplate) tplCollectNodeAnnotation(
	thread *starlark.Thread, f *starlark.Builtin,
	args starlark.Tuple, kwargs []starlark.Tuple,
) (starlark.Value, error) {
	return e.ctxs[len(e.ctxs)-1].TplCollectNodeAnnotation(thread, f, args, kwargs)
}

func (e *CompiledTemplate) tplStartNode(
	thread *starlark.Thread, f *starlark.Builtin,
	args starlark.Tuple, kwargs []starlark.Tuple,
) (starlark.Value, error) {
	return e.ctxs[len(e.ctxs)-1].TplStartNode(thread, f, args, kwargs)
}

func (e *CompiledTemplate) TplReplaceNode(
	thread *starlark.Thread, f *starlark.Builtin,
	args starlark.Tuple, kwargs []starlark.Tuple,
) (starlark.Value, error) {
	return e.ctxs[len(e.ctxs)-1].TplReplace(thread, f, args, kwargs)
}
