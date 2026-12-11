package compile

import (
	"github.com/howarddierking/event-model-binding-axon/internal/model"
)

// Classify works out which of Event Modeling's four canonical patterns a slice follows, from its
// edges alone. The model never declares a pattern: it is a consequence of the slice's shape.
//
//	readModel --> automation --> command, read side fed by an externalEvent   Translation
//	readModel --> automation --> command, read side all domainEvents          Automation
//	ui --> command --> event(s)                                                Command
//	externalEvent --> command, no view or automation                          Translation (abbreviated)
//	domainEvent --> command, no view or automation                            Automation (abbreviated)
//	event(s) --> readModel, optionally --> ui, no command                     View
//
// Automation and Translation have the same shape. externalEvent is the only thing in the DSL
// that marks a system boundary, so it is the only way to tell them apart. A slice triggered by an
// event is never a Command, whose trigger is a person.
func Classify(m *model.Model, s *model.Slice) (pattern string, abbreviated bool) {
	kind := func(id string) string {
		if e, ok := m.Element(id); ok {
			return e.Kind
		}
		return ""
	}
	isEvent := func(k string) bool { return k == model.KindDomainEvent || k == model.KindExternalEvent }

	var viewToAutomation, automationToCommand, uiToCommand, hasCommand bool
	var externalToCommand, domainToCommand, eventToView bool
	readModels := map[string]bool{}
	for _, e := range s.Edges {
		from, to := kind(e.From), kind(e.To)
		if from == model.KindCommand || to == model.KindCommand {
			hasCommand = true
		}
		switch {
		case from == model.KindReadModel && to == model.KindAutomation:
			viewToAutomation = true
			readModels[e.From] = true
		case from == model.KindAutomation && to == model.KindCommand:
			automationToCommand = true
		case from == model.KindUI && to == model.KindCommand:
			uiToCommand = true
		case from == model.KindExternalEvent && to == model.KindCommand:
			externalToCommand = true
		case from == model.KindDomainEvent && to == model.KindCommand:
			domainToCommand = true
		case isEvent(from) && to == model.KindReadModel:
			eventToView = true
		}
	}

	switch {
	case viewToAutomation && automationToCommand:
		// The read side is the events feeding the automation's read models within this slice.
		for _, e := range s.Edges {
			if readModels[e.To] && kind(e.From) == model.KindExternalEvent {
				return model.PatternTranslation, false
			}
		}
		return model.PatternAutomation, false
	case uiToCommand:
		return model.PatternCommand, false
	case externalToCommand && !viewToAutomation:
		return model.PatternTranslation, true
	case domainToCommand && !viewToAutomation:
		return model.PatternAutomation, true
	case eventToView && !hasCommand:
		return model.PatternView, false
	}
	return model.PatternUnclassified, false
}
