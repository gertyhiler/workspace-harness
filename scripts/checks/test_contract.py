import unittest

from jsonschema import ValidationError

from gate import fixture, parse, validate


class Contract(unittest.TestCase):
    def setUp(self):
        self.records = fixture()
        self.items = {x["id"]: x for _, x in self.records}

    def reject(self, name, **patch):
        self.items[name].update(patch)
        with self.assertRaises((ValueError, ValidationError)):
            validate(self.records)

    def test_shared_service(self):
        self.assertEqual(validate(self.records)["mail"]["groups"], ["travel", "editorial"])

    def test_cycle(self):
        self.reject("travel", parent="services")

    def test_dependency_cycles_allowed(self):
        self.items["mail"]["dependencies"] = ["web"]
        validate(self.records)

    def test_default(self):
        self.reject("travel", default_project="magazine")

    def test_duplicate(self):
        self.reject("billing", id="booking")

    def test_checkout(self):
        self.reject("billing", path=self.items["web"]["path"])

    def test_missing_dependency(self):
        self.reject("web", dependencies=["missing"])

    def test_unknown_setting(self):
        self.reject("studio", command="untrusted")

    def test_invalid_paths(self):
        for p in ["../private", "/root", "D:/app", "~/.config", "a/../b",
                  "a//b", "a/./b", r"\\server\app", "apps/travel/"]:
            with self.subTest(p=p), self.assertRaises(ValidationError):
                self.items["web"]["path"] = p
                validate(self.records)

    def test_bad_knowledge(self):
        self.reject("booking", knowledge=[{"title": "x", "url": "https://user@example.org"}])

    def test_ambiguous_yaml(self):
        for sample in ["a: 1\na: 2", "a: &a 1\nb: *a", "a: !!str hello"]:
            with self.assertRaises(ValueError):
                parse(sample)
