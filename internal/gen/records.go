package gen

import (
	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// How a generated record treats missing values.
type guard int

const (
	// guardNone: a plain record. Events, rows and external events are facts already checked.
	guardNone guard = iota
	// guardRequired: every reference component is required, checked in the compact constructor.
	// Commands and service requests: a command is total (INV-2).
	guardRequired
	// guardNullable: every reference component may be null. Service replies: which fields a reply
	// fills depends on the outcome, and the model doesn't say which.
	guardNullable
)

// record writes a complete top-level record: `<decl>(fields) { guards }`.
func (g *generator) record(f *file, decl string, fields []model.Field, how guard) {
	g.recordWith(f, "", decl, fields, how, nil)
}

// recordWith writes a record at the given indent, then calls extra (if any) to add members
// inside its body before the closing brace.
func (g *generator) recordWith(f *file, indent, decl string, fields []model.Field, how guard, extra func()) {
	f.body.WriteString(indent + decl + "(")
	for i, fld := range fields {
		f.useType(fld.Type)
		if i > 0 {
			f.body.WriteString(", ")
		}
		if how == guardNullable && !isPrimitive(fld.Type) {
			f.use("org.jspecify.annotations.Nullable")
			f.body.WriteString("@Nullable ")
		}
		f.body.WriteString(javaType[fld.Type] + " " + fld.Name)
	}
	f.body.WriteString(") {\n")

	if how == guardRequired {
		var guarded []model.Field
		for _, fld := range fields {
			if !isPrimitive(fld.Type) {
				guarded = append(guarded, fld)
			}
		}
		if len(guarded) > 0 {
			f.use(g.sharedPackage() + ".Require")
			name := decl[lastSpace(decl)+1:]
			f.line("")
			f.line("%s    public %s {", indent, name)
			for _, fld := range guarded {
				fn := "present"
				if fld.Type == "string" {
					fn = "text"
				}
				f.line("%s        %s = Require.%s(%s, %q);", indent, fld.Name, fn, fld.Name, fld.Name)
			}
			f.line("%s    }", indent)
		}
	}
	if extra != nil {
		extra()
	}
	f.line("%s}", indent)
}

func lastSpace(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == ' ' {
			return i
		}
	}
	return -1
}
