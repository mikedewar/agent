package turtle

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/knakk/rdf"
)

// Triple is an RDF triple in N-Triples-ish canonical form. Subjects and
// predicates are IRIs or blank nodes; objects are IRIs, blank nodes or
// literals. Values are serialised in their canonical N-Triples form so
// that two Triples compare with ==.
type Triple struct {
	S string // "<iri>" or "_:bN"
	P string // "<iri>"
	O string // "<iri>", "_:bN", or a quoted literal with optional datatype/lang
}

// Parse decodes a Turtle 1.1 document into a slice of triples. The slice
// is not sorted; use Canonicalise if you need a stable ordering for
// comparison. Blank-node labels are preserved exactly as the parser
// emits them.
func Parse(r io.Reader) ([]Triple, error) {
	dec := rdf.NewTripleDecoder(r, rdf.Turtle)
	var out []Triple
	for {
		t, err := dec.Decode()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("turtle: parse: %w", err)
		}
		out = append(out, Triple{
			S: termToCanonical(t.Subj),
			P: termToCanonical(t.Pred),
			O: termToCanonical(t.Obj),
		})
	}
}

// Serialise writes the triples as Turtle. The current implementation
// emits one triple per line in subject/predicate/object form, which is
// a valid Turtle 1.1 document (every N-Triples document is one). This
// keeps round-trip behaviour obvious during the spike; phase 1 can add
// prefix compression once the world-model shape is pinned down.
func Serialise(w io.Writer, triples []Triple) error {
	enc := rdf.NewTripleEncoder(w, rdf.Turtle)
	defer enc.Close()
	for _, tr := range triples {
		t, err := canonicalToTriple(tr)
		if err != nil {
			return err
		}
		if err := enc.Encode(t); err != nil {
			return fmt.Errorf("turtle: serialise: %w", err)
		}
	}
	return nil
}

// Canonicalise sorts and de-duplicates the triples into a form stable
// enough for isomorphism checks when there are no blank nodes. With
// blank nodes, callers should also pass the triples through
// CanonicaliseBlanks (not implemented in the spike — see the note).
func Canonicalise(triples []Triple) []Triple {
	seen := make(map[Triple]struct{}, len(triples))
	out := make([]Triple, 0, len(triples))
	for _, t := range triples {
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].S != out[j].S {
			return out[i].S < out[j].S
		}
		if out[i].P != out[j].P {
			return out[i].P < out[j].P
		}
		return out[i].O < out[j].O
	})
	return out
}

// termToCanonical returns the N-Triples-ish canonical form of a term.
// IRI → "<iri>", blank → "_:label", literal → "\"lex\"[@lang|^^<dt>]"
// with the standard NTriples escaping for the lexical form.
func termToCanonical(term rdf.Term) string {
	switch v := term.(type) {
	case rdf.IRI:
		return "<" + v.String() + ">"
	case rdf.Blank:
		return "_:" + v.String()
	case rdf.Literal:
		lex := escapeLiteral(v.String())
		dt := v.DataType.String()
		switch {
		case v.Lang() != "":
			return "\"" + lex + "\"@" + v.Lang()
		case dt != "" && dt != "http://www.w3.org/2001/XMLSchema#string" && dt != "http://www.w3.org/1999/02/22-rdf-syntax-ns#langString":
			return "\"" + lex + "\"^^<" + dt + ">"
		default:
			return "\"" + lex + "\""
		}
	default:
		return ""
	}
}

func escapeLiteral(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// canonicalToTriple is the reverse of termToCanonical for the subject,
// predicate and object fields of Triple. It only handles the forms
// termToCanonical emits.
func canonicalToTriple(tr Triple) (rdf.Triple, error) {
	s, err := decodeTerm(tr.S)
	if err != nil {
		return rdf.Triple{}, fmt.Errorf("subject %q: %w", tr.S, err)
	}
	p, err := decodeTerm(tr.P)
	if err != nil {
		return rdf.Triple{}, fmt.Errorf("predicate %q: %w", tr.P, err)
	}
	o, err := decodeTerm(tr.O)
	if err != nil {
		return rdf.Triple{}, fmt.Errorf("object %q: %w", tr.O, err)
	}
	subj, ok := s.(rdf.Subject)
	if !ok {
		return rdf.Triple{}, fmt.Errorf("subject %q is not a subject", tr.S)
	}
	pred, ok := p.(rdf.Predicate)
	if !ok {
		return rdf.Triple{}, fmt.Errorf("predicate %q is not a predicate", tr.P)
	}
	obj, ok := o.(rdf.Object)
	if !ok {
		return rdf.Triple{}, fmt.Errorf("object %q is not an object", tr.O)
	}
	return rdf.Triple{Subj: subj, Pred: pred, Obj: obj}, nil
}

func decodeTerm(s string) (rdf.Term, error) {
	switch {
	case strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">"):
		iri, err := rdf.NewIRI(s[1 : len(s)-1])
		if err != nil {
			return nil, err
		}
		return iri, nil
	case strings.HasPrefix(s, "_:"):
		return rdf.NewBlank(s[2:])
	case strings.HasPrefix(s, "\""):
		return decodeLiteral(s)
	}
	return nil, fmt.Errorf("unrecognised term form")
}

func decodeLiteral(s string) (rdf.Term, error) {
	end := strings.LastIndex(s, "\"")
	if end <= 0 {
		return nil, fmt.Errorf("literal missing closing quote")
	}
	lex := unescapeLiteral(s[1:end])
	rest := s[end+1:]
	switch {
	case strings.HasPrefix(rest, "@"):
		return rdf.NewLangLiteral(lex, rest[1:])
	case strings.HasPrefix(rest, "^^<") && strings.HasSuffix(rest, ">"):
		dt := rest[3 : len(rest)-1]
		iri, err := rdf.NewIRI(dt)
		if err != nil {
			return nil, err
		}
		return rdf.NewTypedLiteral(lex, iri), nil
	case rest == "":
		return rdf.NewLiteral(lex)
	}
	return nil, fmt.Errorf("unrecognised literal suffix %q", rest)
}

func unescapeLiteral(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		i++
		switch s[i] {
		case '\\':
			b.WriteByte('\\')
		case '"':
			b.WriteByte('"')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
