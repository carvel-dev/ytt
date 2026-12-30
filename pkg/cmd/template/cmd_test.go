// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package template_test

import (
	"os"
	"testing"

	cmdtpl "carvel.dev/ytt/pkg/cmd/template"
	"carvel.dev/ytt/pkg/cmd/ui"
	"carvel.dev/ytt/pkg/experiments"
	"carvel.dev/ytt/pkg/files"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMain is invoked when any tests are run in this package, *instead of* those tests being run directly.
// This allows for setup to occur before *any* test is run.
func TestMain(m *testing.M) {
	experiments.ResetForTesting()
	os.Setenv(experiments.Env, "validations")

	exitVal := m.Run() // execute the specified tests

	os.Exit(exitVal) // required in order to properly report the error level when tests fail.
}

func TestLoad(t *testing.T) {
	yamlTplData := []byte(`
#@ load("@ytt:data", "data")
#@ load("funcs/funcs.lib.yml", "yamlfunc")
#@ load("funcs/funcs.lib.txt", "textfunc")
#@ load("funcs/funcs.star", "starfunc")
yamlfunc: #@ yamlfunc()
textfunc: #@ textfunc()
starfunc: #@ starfunc()
listdata: #@ data.list()
loaddata: #@ data.read("funcs/funcs.star")`)

	expectedYAMLTplData := `yamlfunc:
  yamlfunc: yamlfunc
textfunc: textfunc
starfunc:
- 1
- 2
listdata:
- tpl.yml
- funcs/funcs.lib.yml
- funcs/funcs.lib.txt
- funcs/funcs.star
loaddata: |2-

  def starfunc():
    return [1,2]
  end
`

	yamlFuncsData := []byte(`
#@ def/end yamlfunc():
yamlfunc: yamlfunc`)

	starlarkFuncsData := []byte(`
def starfunc():
  return [1,2]
end`)

	txtFuncsData := []byte(`(@ def textfunc(): @)textfunc(@ end @)`)

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/funcs.lib.yml", yamlFuncsData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/funcs.lib.txt", txtFuncsData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/funcs.star", starlarkFuncsData)),
	}

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	require.NoError(t, out.Err)
	require.Len(t, out.Files, 1, "unexpected number of output files")

	file := out.Files[0]

	assert.Equal(t, "tpl.yml", file.RelativePath())
	assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))
}

func TestTemplateReplaceFromLoadedModule(t *testing.T) {
	config := []byte(`
#@ load("job.lib.yml", "job")
jobs:
- _: #@ job("build")
- _: #@ job("test")`)

	job := []byte(`
#@ load("@ytt:template", "template")
#@ load("labels.star", "labels")
#@ def config(name):
name: #@ name
metadata:
  _: #@ labels(name)
#@ end
#@ def job(name):
#@   return template.replace(config(name))
#@ end`)

	labels := []byte(`
load("@ytt:template", "template")
def labels(name):
  return template.replace({"app": name})
end`)

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("config.yml", config)),
		files.MustNewFileFromSource(files.NewBytesSource("job.lib.yml", job)),
		files.MustNewFileFromSource(
			files.NewBytesSource("labels.star", labels)),
	})

	runAndCompare(t, filesToProcess, `jobs:
- name: build
  metadata:
    app: build
- name: test
  metadata:
    app: test
`)
}

func TestTemplateReplaceAfterCaughtModuleError(t *testing.T) {
	config := []byte(`
#@ load("@ytt:assert", "assert")
#@ load("@ytt:template", "template")
#@ load("helper.lib.yml", "bad")
#@ _, err = assert.try_to(bad)
_: #@ template.replace({"caught": err != None})`)
	helper := []byte(`
#@ load("@ytt:assert", "assert")
#@ def bad():
value: #@ assert.fail("expected failure")
#@ end`)

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("config.yml", config)),
		files.MustNewFileFromSource(
			files.NewBytesSource("helper.lib.yml", helper)),
	})
	runAndCompare(t, filesToProcess, "caught: true\n")
}

func TestTemplateReplaceWithoutTemplateContext(t *testing.T) {
	config := []byte(`#@ load("config.star", "value")
result: #@ value`)
	module := []byte(`
load("@ytt:template", "template")
value = template.replace({})`)

	input := cmdtpl.Input{Files: []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("config.yml", config)),
		files.MustNewFileFromSource(
			files.NewBytesSource("config.star", module)),
	}}
	out := cmdtpl.NewOptions().RunWithFiles(input, ui.NewTTY(false))
	require.ErrorContains(t, out.Err,
		"template.replace: requires an active template context")
}

func TestDataListRelativeToDir(t *testing.T) {
	yamlTplData := []byte(`
#@ load("@ytt:data", "data")
#@ load("funcs/funcs.lib.yml", "nested_data_list", "nested_data_read")

rootlist: #@ data.list()
rootdata: #@ data.read("funcs/data")

nestedlist: #@ nested_data_list()
nesteddata: #@ nested_data_read()`)

	expectedYAMLTplData := `rootlist:
- tpl.yml
- funcs/funcs.lib.yml
- funcs/data
rootdata: |-
  data
  data
nestedlist:
  list:
  - funcs.lib.yml
  - data
nesteddata:
  data: |-
    data
    data
`

	yamlFuncsData := []byte(`
#@ load("@ytt:data", "data")

#@ def/end nested_data_list():
list: #@ data.list()

#@ def/end nested_data_read():
data: #@ data.read("data")`)

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/funcs.lib.yml", yamlFuncsData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/data", []byte("data\ndata"))),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/lib1/other", []byte("lib1\ndata"))),
	})

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	require.NoError(t, out.Err)
	require.Len(t, out.Files, 1, "unexpected number of output files")

	file := out.Files[0]

	assert.Equal(t, "tpl.yml", file.RelativePath())
	assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))
}

func TestDataListRelativeToLibraryRoot(t *testing.T) {
	yamlTplData := []byte(`
#@ load("@ytt:data", "data")
#@ load("funcs/funcs.lib.yml", "nested_data_list", "nested_data_read")

rootlist: #@ data.list("/")
rootdata: #@ data.read("/funcs/data")

nestedlist: #@ nested_data_list()
nesteddata: #@ nested_data_read()`)

	yamlFuncsTplData := []byte(`
#@ load("@ytt:data", "data")
#@ load("funcs.lib.yml", "nested_data_list", "nested_data_read")

rootlist: #@ data.list("/")
rootdata: #@ data.read("/funcs/data")

nestedlist: #@ nested_data_list()
nesteddata: #@ nested_data_read()
`)

	expectedYAMLTplData := `rootlist:
- /tpl.yml
- /funcs/funcs.lib.yml
- /funcs/tpl.yml
- /funcs/data
rootdata: |-
  data
  data
nestedlist:
  list:
  - /tpl.yml
  - /funcs/funcs.lib.yml
  - /funcs/tpl.yml
  - /funcs/data
nesteddata:
  data: |-
    data
    data
`

	yamlFuncsData := []byte(`
#@ load("@ytt:data", "data")

#@ def/end nested_data_list():
list: #@ data.list("/")

#@ def/end nested_data_read():
data: #@ data.read("/funcs/data")`)

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/funcs.lib.yml", yamlFuncsData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/tpl.yml", yamlFuncsTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/data", []byte("data\ndata"))),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/lib1/other", []byte("lib1\ndata"))),
	})

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	require.NoError(t, out.Err)
	require.Len(t, out.Files, 2, "unexpected number of output files")

	file := out.Files[0]

	assert.Equal(t, "tpl.yml", file.RelativePath())
	assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))

	file = out.Files[1]
	assert.Equal(t, "funcs/tpl.yml", file.RelativePath())
	assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))
}

func TestDataListRelativeToLibraryRootWithinALibrary(t *testing.T) {
	yamlTplData := []byte(`
#@ load("@lib1:funcs/funcs.lib.yml", "lib_data_list", "lib_data_read")
liblist: #@ lib_data_list()
libdata: #@ lib_data_read()`)

	expectedYAMLTplData := `liblist:
  liblist1:
  - funcs.lib.yml
  liblist2:
  - /other
  - /funcs/funcs.lib.yml
libdata:
  libdata2: |-
    lib1
    data
`

	yamlLibFuncsData := []byte(`
#@ load("@ytt:data", "data")

#@ def lib_data_list():
liblist1: #@ data.list()
liblist2: #@ data.list("/")
#@ end

#@ def lib_data_read():
libdata2: #@ data.read("/other")
#@ end`)

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/lib1/other", []byte("lib1\ndata"))),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/lib1/funcs/funcs.lib.yml", yamlLibFuncsData)),
	})

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	require.NoError(t, out.Err)
	require.Len(t, out.Files, 1, "unexpected number of output files")

	file := out.Files[0]

	assert.Equal(t, "tpl.yml", file.RelativePath())
	assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))
}

func TestBacktraceAcrossFiles(t *testing.T) {
	yamlTplData := []byte(`
#@ load("funcs/funcs.lib.yml", "some_data")
#! line
#! other line
#! another line
#@ def another_data():
#@   return some_data()
#@ end
simple_key: #@ another_data()
`)

	yamlFuncsData := []byte(`
#@ def some_data():
#@   return 1+"2"
#@ end
`)

	expectedErr := `
- unknown binary op: int + string
    in some_data
      funcs/funcs.lib.yml:3 | #@   return 1+"2"
    in another_data
      tpl.yml:7 | #@   return some_data()
    in <toplevel>
      tpl.yml:9 | simple_key: #@ another_data()`

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/funcs.lib.yml", yamlFuncsData)),
	}

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)
	require.EqualError(t, out.Err, expectedErr)
}

func TestStarlarkErrorIncludesFilename(t *testing.T) {
	starlarkData := []byte(`def testfunc():
  wrong
end`)

	expectedErr := "Evaluating starlark template: \n" +
		"- undefined: wrong\n" +
		"    funcs.star:2 |   wrong"

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(
			files.NewBytesSource("funcs.star", starlarkData),
		),
	}

	testUI := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, testUI)
	require.EqualError(t, out.Err, expectedErr)
}

func TestDisallowDirectLibraryLoading(t *testing.T) {
	yamlTplData := []byte(`#@ load("_ytt_lib/data.lib.star", "data")`)

	expectedErr := `
- cannot load _ytt_lib/data.lib.star: Expected to find file '_ytt_lib/data.lib.star', but did not: Encountered private library '_ytt_lib'
    in <toplevel>
      tpl.yml:1 | #@ load("_ytt_lib/data.lib.star", "data")`

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/data.lib.star", []byte("data = 3"))),
	}

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)
	require.EqualError(t, out.Err, expectedErr)
}

func TestRelativeLoadInLibraries(t *testing.T) {
	yamlTplData := []byte(`
#@ load("@library1:funcs.lib.yml", "yamlfunc")
#@ load("@library1:sub-dir/funcs.lib.txt", "textfunc")
#@ load("@library2:funcs.star", "starfunc")
#@ load("funcs.star", "localstarfunc")
yamlfunc: #@ yamlfunc()
textfunc: #@ textfunc()
starfunc: #@ starfunc()
localstarfunc: #@ localstarfunc()`)

	expectedYAMLTplData := `yamlfunc:
  yamlfunc: textfunc
textfunc: textfunc
starfunc:
- 1
- 2
localstarfunc:
- 3
- 4
`

	yamlFuncsData := []byte(`
#@ load("sub-dir/funcs.lib.txt", "textfunc")
#@ def/end yamlfunc():
yamlfunc: #@ textfunc()`)

	starlarkFuncsData := []byte(`
load("@funcs:funcs.star", "libstarfunc")
def starfunc():
  return libstarfunc()
end`)

	starlarkFuncsLibData := []byte(`
def libstarfunc():
  return [1,2]
end`)

	localStarlarkFuncsData := []byte(`
def localstarfunc():
  return [3,4]
end`)

	txtFuncsData := []byte(`(@ def textfunc(): @)textfunc(@ end @)`)

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs.star", localStarlarkFuncsData)),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/library1/funcs.lib.yml", yamlFuncsData)),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/library1/sub-dir/funcs.lib.txt", txtFuncsData)),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/library2/funcs.star", starlarkFuncsData)),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/library2/_ytt_lib/funcs/funcs.star", starlarkFuncsLibData)),
	}

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	require.NoError(t, out.Err)
	require.Len(t, out.Files, 1, "unexpected number of output files")

	file := out.Files[0]

	assert.Equal(t, "tpl.yml", file.RelativePath())
	assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))
}

func TestRelativeLoadInLibrariesForNonRootTemplates(t *testing.T) {
	expectedYAMLTplData := `libstarfunc:
- 1
- 2
`

	nonTopLevelYmlTplData := []byte(`
#@ load("@funcs:funcs.star", "libstarfunc")
libstarfunc: #@ libstarfunc()`)

	nonTopLevelStarlarkFuncsLibData := []byte(`
def libstarfunc():
  return [1,2]
end`)

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("non-top-level/tpl.yml", nonTopLevelYmlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("non-top-level/_ytt_lib/funcs/funcs.star", nonTopLevelStarlarkFuncsLibData)),
	}

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	require.NoError(t, out.Err)
	require.Len(t, out.Files, 1, "unexpected number of output files")

	file := out.Files[0]

	assert.Equal(t, "non-top-level/tpl.yml", file.RelativePath())
	assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))
}

func TestIgnoreUnknownCommentsFalse(t *testing.T) {
	yamlTplData := []byte(`
# plain YAML comment
#@ load("funcs/funcs.lib.yml", "yamlfunc")
yamlfunc: #@ yamlfunc()`)

	yamlFuncsData := []byte(`
#@ def/end yamlfunc():
yamlfunc: yamlfunc`)

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/funcs.lib.yml", yamlFuncsData)),
	}

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)
	require.Error(t, out.Err)

	expectedErr := "Failed to parse line 2: '# plain YAML comment'"
	require.Contains(t, out.Err.Error(), expectedErr)
}

func TestIgnoreUnknownCommentsTrue(t *testing.T) {
	yamlTplData := []byte(`
# plain YAML comment
#@ load("funcs/funcs.lib.yml", "yamlfunc")
yamlfunc: #@ yamlfunc()`)

	expectedYAMLTplData := `yamlfunc:
  yamlfunc: yamlfunc
`

	yamlFuncsData := []byte(`
#@ def/end yamlfunc():
yamlfunc: yamlfunc`)

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/funcs.lib.yml", yamlFuncsData)),
	}

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()
	opts.IgnoreUnknownComments = true

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	require.NoError(t, out.Err)
	require.Len(t, out.Files, 1, "unexpected number of output files")

	file := out.Files[0]

	assert.Equal(t, "tpl.yml", file.RelativePath())
	assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))
}

func TestParseErrTemplateFile(t *testing.T) {
	yamlTplData := []byte(`
key: val
yamlfunc yamlfunc`)

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
	}

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)
	expectedErr := "Unmarshaling YAML template 'tpl.yml': yaml: line 4: could not find expected ':'"
	require.EqualError(t, out.Err, expectedErr)
}

func TestParseErrLoadFile(t *testing.T) {
	yamlTplData := []byte(`
#@ load("funcs/funcs.lib.yml", "yamlfunc")
yamlfunc: #@ yamlfunc()`)

	yamlFuncsData := []byte(`
#@ def yamlfunc():
key: val
yamlfunc yamlfunc
#@ end`)

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("funcs/funcs.lib.yml", yamlFuncsData)),
	}

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)
	require.Error(t, out.Err)

	expectedErr := "cannot load funcs/funcs.lib.yml: Unmarshaling YAML template 'funcs/funcs.lib.yml': yaml: line 5: could not find expected ':'"
	require.Contains(t, out.Err.Error(), expectedErr)
}

func TestPlainYAMLNoTemplateProcessing(t *testing.T) {
	t.Run("when explicitly marked as `yaml-plain`", func(t *testing.T) {
		yamlTplData := []byte(`
#@ load("funcs/funcs.lib.yml", "yamlfunc")
annotation: 5 #@ 1 + 2
text_template: (@= "string" @)
versions:
- &version
  name: v1alpha1
  served: true
- << : *version
  name: v1beta1
- << : *version
  name: v1
  storage: true
- << : *version
`)

		expectedYAMLTplData := `annotation: 5
text_template: (@= "string" @)
versions:
- name: v1alpha1
  served: true
- name: v1beta1
  served: true
- name: v1
  served: true
  storage: true
- name: v1alpha1
  served: true
`

		filesToProcess := []*files.File{
			files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		}

		filesToProcess[0].MarkTemplate(false)

		ui := ui.NewTTY(false)
		opts := cmdtpl.NewOptions()

		out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

		require.NoError(t, out.Err)
		require.Len(t, out.Files, 1, "unexpected number of output files")

		file := out.Files[0]

		assert.Equal(t, "tpl.yml", file.RelativePath())
		assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))
	})
	t.Run("when YAML file contains no YAML templating", func(t *testing.T) {
		yamlTplData := []byte(`
# load("funcs/funcs.lib.yml", "yamlfunc")
annotation: 5 # 1 + 2
text_template: (@= "string" @)`)

		expectedYAMLTplData := `annotation: 5
text_template: (@= "string" @)
`

		filesToProcess := []*files.File{
			files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		}

		ui := ui.NewTTY(false)
		opts := cmdtpl.NewOptions()

		out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)
		require.NoError(t, out.Err)
		require.Len(t, out.Files, 1, "unexpected number of output files")

		file := out.Files[0]

		assert.Equal(t, "tpl.yml", file.RelativePath())
		assert.Equal(t, expectedYAMLTplData, string(file.Bytes()))
	})
}

func TestPlainTextNoTemplateProcessing(t *testing.T) {
	txtTplData := []byte(`text (@= "string" @)`)
	expectedTxtTplData := `text (@= "string" @)`

	filesToProcess := []*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.txt", txtTplData)),
	}

	filesToProcess[0].MarkTemplate(false)

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	require.NoError(t, out.Err)
	require.Len(t, out.Files, 1, "unexpected number of output files")

	file := out.Files[0]

	assert.Equal(t, "tpl.txt", file.RelativePath())
	assert.Equal(t, expectedTxtTplData, string(file.Bytes()))
}

func TestStrictInTemplate(t *testing.T) {
	yamlTplData := []byte(`
#@ load("@ytt:data", "data")
data_int: #@ data.values.int
data_str: yes`)

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
	})

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()
	opts.StrictYAML = true

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	expectedErr := "Unmarshaling YAML template 'tpl.yml': yaml: Strict parsing: " +
		"Found 'yes' ambigious (could be !!str or !!bool)"
	require.EqualError(t, out.Err, expectedErr)
}

func TestStrictInDataValues(t *testing.T) {
	yamlTplData := []byte(`
#@ load("@ytt:data", "data")
data_int: #@ data.values.int
data_str: #@ data.values.str`)

	yamlData := []byte(`
#@data/values
---
int: 123
str: yes`)

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("data.yml", yamlData)),
	})

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()
	opts.StrictYAML = true

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	expectedErr := "Unmarshaling YAML template 'data.yml': yaml: Strict parsing: " +
		"Found 'yes' ambigious (could be !!str or !!bool)"
	require.EqualError(t, out.Err, expectedErr)
}

func TestStrictInDataValueFlags(t *testing.T) {
	yamlTplData := []byte(`
#@ load("@ytt:data", "data")
data_int: #@ data.values.int
data_str: #@ data.values.str`)

	yamlData := []byte(`
#@data/values
---
int:
str: `)

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("tpl.yml", yamlTplData)),
		files.MustNewFileFromSource(files.NewBytesSource("data.yml", yamlData)),
	})

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()
	opts.StrictYAML = true
	opts.DataValuesFlags = cmdtpl.DataValuesFlags{
		KVsFromYAML: []string{"str=yes"},
	}

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	expectedErr := "Extracting data value from KV: Deserializing value for key 'str': " +
		"Deserializing YAML value: yaml: Strict parsing: Found 'yes' ambigious (could be !!str or !!bool)"
	require.EqualError(t, out.Err, expectedErr)
}

func TestLoadNestedYttLib(t *testing.T) {
	configTplData := []byte(`
#@ load("@dir:dir2/config.lib.yml", "func1")
func1: #@ func1()`)

	dir2ConfigLibData := []byte(`
#@ load("@dir3:funcs.lib.yml", "func2")
#@ def func1():
func2: #@ func2()
#@ end`)

	dir3FuncsLibData := []byte(`
#@ def func2():
func2: true
#@ end`)

	expectedYAMLTplData := `func1:
  func2:
    func2: true
`

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("config.yml", configTplData)),
		// Note that config.lib.yml is under another directory level
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/dir/dir2/config.lib.yml", dir2ConfigLibData)),
		files.MustNewFileFromSource(files.NewBytesSource("_ytt_lib/dir/dir2/_ytt_lib/dir3/funcs.lib.yml", dir3FuncsLibData)),
	})

	runAndCompare(t, filesToProcess, expectedYAMLTplData)
}

func TestLoadYTTModuleFailEarly(t *testing.T) {
	configTplData := []byte(`#@ load("@ytt:not-exist", "a")`)

	filesToProcess := files.NewSortedFiles([]*files.File{
		files.MustNewFileFromSource(files.NewBytesSource("config.yml", configTplData)),
	})

	ui := ui.NewTTY(false)
	opts := cmdtpl.NewOptions()

	out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

	require.Error(t, out.Err)

	expectedErr := "cannot load @ytt:not-exist: builtin ytt library does not have module 'not-exist'"
	require.Contains(t, out.Err.Error(), expectedErr)
}

func TestBuildingInvalidYAMLFailsFast(t *testing.T) {
	t.Run("setting document value to DocumentSet", func(t *testing.T) {
		tpl := []byte(`
#@ def/end docset():
---
foo: true

--- #@ docset()
`)

		filesToProcess := files.NewSortedFiles([]*files.File{
			files.MustNewFileFromSource(files.NewBytesSource("template.yml", tpl)),
		})

		ui := ui.NewTTY(false)
		opts := cmdtpl.NewOptions()

		out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)
		require.Error(t, out.Err)
		require.Contains(t, out.Err.Error(), "documents can only contain arrays, maps, or scalars")
	})
	t.Run("setting map item to DocumentSet", func(t *testing.T) {
		tpl := []byte(`
#@ def/end docset():
---
foo: true

---
bar: #@ docset()
`)

		filesToProcess := files.NewSortedFiles([]*files.File{
			files.MustNewFileFromSource(files.NewBytesSource("template.yml", tpl)),
		})

		ui := ui.NewTTY(false)
		opts := cmdtpl.NewOptions()

		out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)

		require.Error(t, out.Err)
		require.Contains(t, out.Err.Error(), "map items can only contain arrays, maps, or scalars")
	})
	t.Run("setting array item to DocumentSet", func(t *testing.T) {
		tpl := []byte(`
#@ def/end docset():
---
foo: true

---
bar:
- #@ docset()
`)

		filesToProcess := files.NewSortedFiles([]*files.File{
			files.MustNewFileFromSource(files.NewBytesSource("template.yml", tpl)),
		})

		ui := ui.NewTTY(false)
		opts := cmdtpl.NewOptions()

		out := opts.RunWithFiles(cmdtpl.Input{Files: filesToProcess}, ui)
		require.Error(t, out.Err)
		require.Contains(t, out.Err.Error(), "array items can only contain maps, arrays, or scalars")
	})
}
