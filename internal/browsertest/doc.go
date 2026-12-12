// Package browsertest drives a headless Chromium for the tests of the two
// pages' scripts, which nothing else runs. It is in no build of the service:
// its code is behind the build tag browser, which only the tests set, and
// it needs the browser, which the lab's builder has.
package browsertest
