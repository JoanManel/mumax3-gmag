# server-test

Copy this directory into the working directory of a test MuMax-server.
The six independent .mx3 files create their own .out directories.
01 is a relaxation; 02–05 exercise short time integrations; 06 is a
somewhat larger integration intended for testing a veto during a job.
Simulated time is not wall-clock time; measure on the actual GPU.
Use an isolated test queue and peer scan range if you do not want official
nodes to claim these jobs. No existing results are included. To repeat,
use a fresh copy rather than deleting results from an active queue.
These scripts have not yet been executed on physical GPUs.
