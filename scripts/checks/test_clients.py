import json
import unittest

from clients import check_opencode


def request(count, *, title=False):
    messages = [{"role": "system", "content": "[WH workspace]" * count}]
    if title:
        messages.append({"role": "user", "content": "Generate a title"})
    messages.append({"role": "user", "content": "ping"})
    return json.dumps({"messages": messages, "tools": [] if title else [{"name": "read"}]}).encode()


class OpenCodeProbe(unittest.TestCase):
    def test_main_prompt_required(self):
        for count in (0, 1):
            title = request(count, title=True)
            check_opencode([title, request(1)], 1)
            with self.assertRaises(SystemExit):
                check_opencode([request(0), title], 1)
            with self.assertRaises(SystemExit):
                check_opencode([title], count)

    def test_duplicate_and_outside_leak(self):
        with self.assertRaises(SystemExit):
            check_opencode([request(2)], 1)
        check_opencode([request(0)], 0)
        with self.assertRaises(SystemExit):
            check_opencode([request(0), request(1, title=True)], 0)
