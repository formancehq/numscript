package interpreter

import (
	"slices"

	"github.com/formancehq/numscript/internal/funds"
	"github.com/formancehq/numscript/internal/parser"
	"github.com/formancehq/numscript/internal/utils"
)

// traverse the script to batch in advance required balance queries

// Function calls in a sent value may read balances changed by earlier
// statements. Defer that statement's prefetch until execution reaches it;
// evaluating its amount during the initial batch can fail on stale balances.
func deferBalanceQuery(statement parser.Statement) bool {
	switch statement := statement.(type) {
	case *parser.SendStatement:
		return sentValueHasFunctionCall(statement.SentValue)
	case *parser.SaveStatement:
		return sentValueHasFunctionCall(statement.SentValue)
	default:
		return false
	}
}

func sentValueHasFunctionCall(value parser.SentValue) bool {
	switch value := value.(type) {
	case *parser.SentValueLiteral:
		return hasFunctionCall(value.Monetary)
	case *parser.SentValueAll:
		return hasFunctionCall(value.Asset)
	default:
		return false
	}
}

func hasFunctionCall(expr parser.ValueExpr) bool {
	switch expr := expr.(type) {
	case *parser.FnCall:
		return true
	case *parser.MonetaryLiteral:
		return hasFunctionCall(expr.Asset) || hasFunctionCall(expr.Amount)
	case *parser.BinaryInfix:
		return hasFunctionCall(expr.Left) || hasFunctionCall(expr.Right)
	case *parser.Prefix:
		return hasFunctionCall(expr.Expr)
	default:
		// Variables have already been bound before balance prefetch begins.
		return false
	}
}

func (st *programState) findBalancesQueriesInStatement(statement parser.Statement) InterpreterError {
	switch statement := statement.(type) {
	case *parser.FnCall:
		return nil

	case *parser.SaveStatement:
		asset, _, err := evaluateSentAmt(&st.evalEnv, statement.SentValue)
		if err != nil {
			return err
		}

		// Although we don't technically need this account's balance rn,
		// having access to the balance simplifies the "save" statement implementation
		// this means that we would have a needless query in the case in which the account
		// which is selected in the "save" statement never actually appears as source
		//
		// this would mean that the "save" statement was not needed in the first place,
		// so preventing this query would hardly be an useful optimization
		account, err := evaluateExprAs(&st.evalEnv, statement.Account, expectAccount)
		if err != nil {
			return err
		}
		st.batchQuery(account, asset, "")
		return nil

	case *parser.SendStatement:
		asset, _, err := evaluateSentAmt(&st.evalEnv, statement.SentValue)
		if err != nil {
			return err
		}
		st.CurrentAsset = asset

		// traverse source
		return st.findBalancesQueries(statement.Source)

	default:
		utils.NonExhaustiveMatchPanic[any](statement)
		return nil
	}
}

func (st *programState) batchQuery(account AccountAddress, asset Asset, color String) {
	if account.Name == "world" {
		return
	}

	item := BalanceQueryItem{
		Account: account.Name,
		Asset:   string(asset),
		Color:   string(color),
		Scope:   account.Scope,
	}

	if !slices.Contains(st.CurrentBalanceQuery, item) {
		st.CurrentBalanceQuery = append(st.CurrentBalanceQuery, item)
	}
}

func (st *programState) runBalancesQuery() error {
	if err := fetchAndPrewarm(st.ctx, st.Store, st.rs, st.CurrentBalanceQuery); err != nil {
		return err
	}
	// reset batch query
	st.CurrentBalanceQuery = BalanceQuery{}
	return nil
}

func (st *programState) findBalancesQueries(source parser.Source) InterpreterError {
	switch source := source.(type) {
	case *parser.SourceAccount:
		account, err := evaluateExprAs(&st.evalEnv, source.ValueExpr, expectAccount)
		if err != nil {
			return err
		}

		color, err := evaluateOptExprAs(&st.evalEnv, source.Color, expectString)
		if err != nil {
			return err
		}

		st.batchQuery(account, st.CurrentAsset, color)
		return nil

	case *parser.SourceWithScaling:
		account, err := evaluateExprAs(&st.evalEnv, source.Address, expectAccount)
		if err != nil {
			return err
		}
		// NOTE we don't query the swap account's balance

		st.batchQuery(account, Asset(funds.AssetToScaledAsset(string(st.CurrentAsset))), "")
		return nil

	case *parser.SourceOverdraft:
		// Skip balance tracking when balance is overdraft
		if source.Bounded == nil {
			return nil
		}

		account, err := evaluateExprAs(&st.evalEnv, source.Address, expectAccount)
		if err != nil {
			return err
		}
		color, err := evaluateOptExprAs(&st.evalEnv, source.Color, expectString)
		if err != nil {
			return err
		}

		st.batchQuery(account, st.CurrentAsset, color)
		return nil

	case *parser.SourceInorder:
		for _, subSource := range source.Sources {
			err := st.findBalancesQueries(subSource)
			if err != nil {
				return err
			}
		}
		return nil

	case *parser.SourceOneof:
		for _, subSource := range source.Sources {
			err := st.findBalancesQueries(subSource)
			if err != nil {
				return err
			}
		}
		return nil

	case *parser.SourceCapped:
		// TODO can this be optimized in some cases?
		return st.findBalancesQueries(source.From)

	case *parser.SourceAllotment:
		for _, item := range source.Items {
			err := st.findBalancesQueries(item.From)
			if err != nil {
				return err
			}
		}
		return nil

	default:
		_ = utils.NonExhaustiveMatchPanic[error](source)
		return nil
	}
}
