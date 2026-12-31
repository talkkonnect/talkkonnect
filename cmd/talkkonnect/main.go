/*
 * talkkonnect headless mumble client/gateway with lcd screen and channel control
 * Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
 *
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at http://mozilla.org/MPL/2.0/.
 *
 * Software distributed under the License is distributed on an "AS IS" basis,
 * WITHOUT WARRANTY OF ANY KIND, either express or implied. See the License
 * for the specific language governing rights and limitations under the
 * License.
 *
 * talkkonnect is the based on talkiepi and barnard by Daniel Chote and Tim Cooper
 *
 * The Initial Developer of the Original Code is
 * Suvir Kumar <suvir@talkkonnect.com>
 * Portions created by the Initial Developer are Copyright (C) Suvir Kumar. All Rights Reserved.
 *
 * Contributor(s):
 *
 * Suvir Kumar <suvir@talkkonnect.com>
 *
 * My Blog is at www.talkkonnect.com
 * The source code is hosted at github.com/talkkonnect
 *
 * main.go -- The Main Function of talkkonnect project
 *
 */

package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"
	"runtime/pprof"

	"github.com/sevlyar/go-daemon"
	"github.com/talkkonnect/talkkonnect"
)

var cpuprofile = flag.String("cpuprofile", "", "write cpu profile `file`")
var memprofile = flag.String("memprofile", "", "write memory profile to `file`")
var serverindex = flag.String("serverindex", "0", "jump to server index [n]")

func main() {
	config := flag.String("config", "/home/talkkonnect/gocode/src/github.com/talkkonnect/talkkonnect/talkkonnect.xml", "full path to talkkonnect.xml configuration file")
	daemonMode := flag.Bool("daemon", false, "run in daemon mode")
	version := flag.Bool("version", false, "print the version and exit")

	flag.Usage = talkkonnectusage
	flag.Parse()

	if *version {
		fmt.Println(talkkonnect.VersionString())
		return
	}

	if *daemonMode {
		log.Println("info: Starting talkkonnect in daemon mode...")
		cntxt := &daemon.Context{
			PidFileName: "talkkonnect-daemon.pid",
			PidFilePerm: 0644,
			LogFileName: "talkkonnect-daemon.log",
			LogFilePerm: 0640,
			WorkDir:     "./",
			Umask:       027,
			Args:        os.Args,
		}

		d, err := cntxt.Reborn()
		if err != nil {
			log.Fatal("error: Unable to run daemon: ", err)
		}
		if d != nil {
			fmt.Println("talkkonnect daemon started.")
			return
		}
		defer cntxt.Release()

		log.Println("info: talkkonnect daemon is now running")
		talkkonnect.DaemonMode = true
	}

	// in the daemon itself, not in the process that starts it
	talkkonnect.AtExit = startProfiles(*cpuprofile, *memprofile)
	exitCode := talkkonnect.Init(*config, *serverindex)
	os.Exit(exitCode)
}

// startProfiles starts the CPU profile. The returned function ends it and writes the memory
// profile; os.Exit runs no deferred calls, so talkkonnect calls it on its way out.
func startProfiles(cpuFile, memFile string) (stop func()) {
	var cpu *os.File
	if cpuFile != "" {
		f, err := os.Create(cpuFile)
		if err != nil {
			log.Fatal("could not create CPU profile: ", err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			log.Fatal("could not start CPU profile: ", err)
		}
		cpu = f
	}
	return func() {
		if cpu != nil {
			pprof.StopCPUProfile()
			if err := cpu.Close(); err != nil {
				log.Println("error: could not write CPU profile: ", err)
			}
		}
		if memFile == "" {
			return
		}
		f, err := os.Create(memFile)
		if err != nil {
			log.Println("error: could not create memory profile: ", err)
			return
		}
		defer f.Close()
		runtime.GC() // get up-to-date statistics
		if err := pprof.WriteHeapProfile(f); err != nil {
			log.Println("error: could not write memory profile: ", err)
		}
	}
}

func talkkonnectusage() {
	fmt.Println("---------------------------------------------------------------------------------------")
	fmt.Println("Usage: talkkonnect [-config=[full path and file to talkkonnect.xml configuration file]]")
	fmt.Println("By Suvir Kumar <suvir@talkkonnect.com>")
	fmt.Println("For more information visit http://www.talkkonnect.com and github.com/talkkonnect")
	fmt.Println("---------------------------------------------------------------------------------------")
	fmt.Println("-config=/home/talkkonnect/gocode/src/github.com/talkkonnect/talkkonnect/talkkonnect.xml")
	fmt.Println("-serverindex=[n] for the index of the enabled server to connect to in XML file")
	fmt.Println("-daemon to run in the background, writes talkkonnect-daemon.pid and talkkonnect-daemon.log")
	fmt.Println("-cpuprofile=[file] and -memprofile=[file] to write pprof profiles when talkkonnect ends")
	fmt.Println("-version for the version")
	fmt.Println("-help for this screen")
}
