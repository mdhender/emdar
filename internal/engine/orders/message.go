package orders

// MessageOrder is a MESSAGE order: text to deliver to another species.
//
//	MESSAGE SP name
//	text ...
//	ZZZ
type MessageOrder struct {
	// To names the recipient. The "SP" is optional, so resolve it with the
	// species names in the game.
	To NameRef
	// Body holds the message lines as read, each normally ending in a
	// newline; the ZZZ line is not included.
	Body []string
	// Unterminated is set when the file ended before a ZZZ line. The C
	// engine then treats the rest of the file as the message.
	Unterminated bool
}

// Verb returns Message.
func (MessageOrder) Verb() Verb { return Message }

// parseMessage parses a MESSAGE order. Parse has already read its body.
// fhc: do_MESSAGE_command.
func parseMessage(c Command) (Order, error) {
	return MessageOrder{To: c.Scanner().NameRef(), Body: c.Body, Unterminated: c.Unterminated}, nil
}
