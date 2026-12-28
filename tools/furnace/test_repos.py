"""Repository identities; no network."""
import unittest

import testsupport  # noqa: F401  (puts the tracker on the path)
from tracker.repos import is_identity, normalise


class IdentityTests(unittest.TestCase):
    def test_every_way_to_write_one_remote_gives_one_identity(self):
        for url in ("git@github.com:Example/Garden.git", "ssh://git@github.com/example/garden", "https://github.com/example/garden/",
                    "https://github.com:443/example/garden.git", "ssh://git@ssh.github.com:443/example/garden.git",
                    "git://github.com/example/garden.git", "github.com:example/garden", " https://GitHub.com/example//garden\n"):
            self.assertEqual(normalise(url), "github.com/example/garden", url)

    def test_credentials_never_become_part_of_an_identity(self):
        for url in ("https://user:s3cret@github.com/example/garden.git", "https://s3cret@github.com/example/garden",
                    "https://github.com/example/garden.git?token=s3cret", "https://github.com/example/garden#s3cret",
                    "s3cret@github.com:example/garden.git", "ssh://user:s3cret@github.com/example/garden",
                    "user:s3cret@github.com:example/garden"):
            self.assertEqual(normalise(url), "github.com/example/garden", url)
        # Not a valid address, so dropped instead of stored.
        self.assertIsNone(normalise("https://user:s3cret/@github.com/example/garden"))

    def test_local_and_unusable_remotes_have_no_identity(self):
        for url in (None, "", "/srv/git/garden.git", "../garden", "file:///srv/garden", "https://github.com", "https://", "ssh://[bad/x",
                    "https://host:notaport/x", "git@github.com:example/gar\nden", "helper::https://x/y"):
            self.assertIsNone(normalise(url), url)

    def test_other_hosts_keep_case_and_unusual_ports(self):
        self.assertEqual(normalise("ssh://git@git.example.org:2222/Team/Garden.git"), "git.example.org:2222/Team/Garden")
        self.assertNotEqual(normalise("git@git.example.org:Team/a"), normalise("git@git.example.org:team/a"))

    def test_only_normalised_text_is_accepted_as_an_identity(self):
        self.assertTrue(is_identity("github.com/example/garden"))
        for value in (None, 5, "", "user:pw@github.com/a/b", "github.com/Example/Garden", "github.com/a/b.git", "../x"):
            self.assertFalse(is_identity(value), value)


if __name__ == "__main__":
    unittest.main()
