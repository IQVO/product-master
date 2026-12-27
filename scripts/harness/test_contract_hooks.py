#!/usr/bin/env python3
"""Tests for the shelf-life hook of scripts/contract_hooks.py.

schemathesis is replaced by a stub, so this runs where it is not installed.
Run: python3 scripts/harness/test_contract_hooks.py
"""
import importlib.util
import os
import sys
import types
import unittest
from unittest import mock

HOOKS = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "contract_hooks.py")


def load_hooks():
    stub = types.ModuleType("schemathesis")
    stub.hook = lambda fn: fn
    spec = importlib.util.spec_from_file_location("contract_hooks", HOOKS)
    module = importlib.util.module_from_spec(spec)
    with mock.patch.dict(sys.modules, {"schemathesis": stub}):
        spec.loader.exec_module(module)
    return module


hooks = load_hooks()


def sent(body, negative=False, with_meta=True):
    """The body that reaches the API after before_call."""
    mode = types.SimpleNamespace(is_negative=negative)
    meta = types.SimpleNamespace(generation=types.SimpleNamespace(mode=mode))
    case = types.SimpleNamespace(body=body, meta=meta if with_meta else None)
    hooks.before_call(None, case, {})
    return case.body


class ShelfLifeBeforeCall(unittest.TestCase):
    def test_negative_cases_are_sent_as_generated(self):
        for body in (
            {"dateBasis": "NONE", "extra": 1},
            {"dateBasis": "NONE", "minDaysAtReceipt": -1},
            {"dateBasis": "EXPIRY", "totalShelfLifeDays": 5, "minDaysAtReceipt": 36501},
        ):
            with self.subTest(body=body):
                self.assertEqual(sent(dict(body), negative=True), body)

    def test_positive_cases_obey_the_rules_between_fields(self):
        self.assertEqual(sent({"dateBasis": "NONE", "minDaysAtShip": 3}), {"dateBasis": "NONE"})
        self.assertEqual(
            sent({"dateBasis": "EXPIRY", "totalShelfLifeDays": 5, "minDaysAtReceipt": 9, "minDaysAtShip": 7}),
            {"dateBasis": "EXPIRY", "totalShelfLifeDays": 5, "minDaysAtReceipt": 5, "minDaysAtShip": 5},
        )
        self.assertEqual(sent({"dateBasis": "EXPIRY", "minDaysAtShip": 1}), {"dateBasis": "EXPIRY", "minDaysAtShip": 0})

    def test_a_case_without_metadata_is_treated_as_positive(self):
        self.assertEqual(sent({"dateBasis": "NONE", "minDaysAtShip": 3}, with_meta=False), {"dateBasis": "NONE"})

    def test_other_bodies_are_left_alone(self):
        for body in (None, [], "dateBasis", {}, {"minDaysAtShip": 3}):
            with self.subTest(body=body):
                self.assertEqual(sent(body), body)


if __name__ == "__main__":
    unittest.main()
