package parse

import (
	"strconv"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// argument = ( expression | spread_argument ) .
// spread_argument = "..." expression .

func Argument(tokens []tok.Token) (arg *ast.Argument, remainder []tok.Token, err error) {
	// fmt.Println("Argument", tokens)

	var spread bool
	remainder, spread = SpreadOp(tokens)

	var expression ast.Expression
	if expression, remainder, err = Expression(remainder); err == nil {
		return ast.NewArgument(expression, spread), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, remainder, ErrNoMatch
}

// arguments = argument { "," argument } .

func Arguments(tokens []tok.Token) (args *ast.Arguments, remainder []tok.Token, err error) {
	// fmt.Println("Arguments", tok.Types(tokens))
	remainder = tokens

	var argsList []*ast.Argument
	for {
		var arg *ast.Argument
		arg, remainder, err = Argument(remainder)
		if err == ErrNoMatch {
			break
		} else if err != nil {
			return nil, tokens, err
		}
		argsList = append(argsList, arg)
		remainder2, found := Comma(remainder)
		if !found {
			break
		}
		if _, _, err = ArgumentLabel(remainder2); err == nil || numericArgumentLabel(remainder2) {
			break // argument label found, so we're done
		}
		if _, _, err = Argument(remainder2); err != nil {
			if err != ErrNoMatch {
				return nil, tokens, err
			}
			break
		}
		remainder = remainder2
	}
	if len(argsList) > 0 {
		return ast.NewArguments(argsList), remainder, nil
	}
	return nil, tokens, ErrNoMatch
}

// argument_label = identifier ":" .

func ArgumentLabel(tokens []tok.Token) (ident *ast.Identifier, remainder []tok.Token, err error) {
	remainder = skipTrivia(tokens)
	if len(remainder) >= 2 && remainder[0].Type == tok.TokID && remainder[1].Type == tok.TokColon {
		return ast.NewIdentifier(remainder[0].Value(), remainder[0].File, remainder[0].Offset, remainder[0].Length), remainder[2:], nil
	}
	return nil, tokens, ErrNoMatch
}

func numericArgumentLabel(tokens []tok.Token) bool {
	tokens = skipTrivia(tokens)
	return len(tokens) >= 2 && tokens[0].Type == tok.TokDecLit && !tokens[0].Invalid && tokens[1].Type == tok.TokColon
}

// labeled_argument = ( identifier ":" argument ) .

func LabeledArgument(tokens []tok.Token) (arg *ast.LabeledArgument, remainder []tok.Token, err error) {
	// fmt.Println("LabeledArgument", tokens)

	var identifier *ast.Identifier
	var ordinal *ast.IntegerLiteral
	if numericArgumentLabel(tokens) {
		ordinal, remainder, err = DecimalLiteral(tokens)
		if _, parseErr := strconv.ParseInt(strings.ReplaceAll(ordinal.Value, "_", ""), 10, 64); parseErr != nil {
			ordinal.Overflow = true
			ordinal.IntegerValue = 0
		}
		remainder = remainder[1:]
	} else if identifier, remainder, err = ArgumentLabel(tokens); err != nil {
		return nil, remainder, err
	}

	var argument *ast.Argument
	if argument, remainder, err = Argument(remainder); err != nil {
		return nil, remainder, err
	}

	result := ast.NewLabeledArgument(identifier, argument)
	result.Ordinal = ordinal
	return result, remainder, nil
}

// labeled_arguments = labeled_argument { "," ( labeled_argument ) } .

func LabeledArguments(tokens []tok.Token) (args *ast.LabeledArguments, remainder []tok.Token, err error) {
	// fmt.Println("LabeledArguments", tok.Types(tokens))
	remainder = tokens

	var argsList []*ast.LabeledArgument
	for {
		var arg *ast.LabeledArgument
		if arg, remainder, err = LabeledArgument(remainder); err == ErrNoMatch {
			break
		} else if err != nil {
			return nil, remainder, err
		}
		argsList = append(argsList, arg)

		remainder2, found := Comma(remainder)
		if !found {
			break
		}
		if _, _, err = LabeledArgument(remainder2); err != nil {
			break
		}
		remainder = remainder2
	}
	if len(argsList) > 0 {
		return ast.NewLabeledArguments(argsList), remainder, nil
	}
	return nil, tokens, ErrNoMatch
}

// arguments_body = labeled_arguments
//                | arguments [ "," labeled_arguments ]

func ArgumentsBody(tokens []tok.Token) (args *ast.Arguments, labeledArgs *ast.LabeledArguments, remainder []tok.Token, err error) {
	// fmt.Println("ArgumentsBody", tok.Types(tokens))

	labeledArgs, remainder, err = LabeledArguments(tokens)
	if err == nil {
		return nil, labeledArgs, remainder, nil
	} else if err != ErrNoMatch {
		return nil, nil, remainder, err
	}

	args, remainder, err = Arguments(remainder)
	if err != nil {
		return nil, nil, remainder, err
	}

	remainder2, found := Comma(remainder)
	if !found {
		return args, nil, remainder, nil
	}

	labeledArgs, remainder2, err = LabeledArguments(remainder2)
	if err == nil {
		return args, labeledArgs, remainder2, nil
	}

	return args, nil, remainder, nil
}
