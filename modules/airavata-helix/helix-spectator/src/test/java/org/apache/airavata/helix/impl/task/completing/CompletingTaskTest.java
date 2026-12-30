/*
 *
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */
package org.apache.airavata.helix.impl.task.completing;

import org.apache.airavata.model.job.JobModel;
import org.apache.airavata.model.status.JobState;
import org.apache.airavata.model.status.JobStatus;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public class CompletingTaskTest {

    private static JobModel job(long creationTime, JobState... states) {
        JobModel job = new JobModel();
        job.setCreationTime(creationTime);
        JobStatus[] statuses = new JobStatus[states.length];
        for (int i = 0; i < states.length; i++) {
            statuses[i] = new JobStatus(states[i]);
            statuses[i].setTimeOfStateChange(creationTime + i);
        }
        job.setJobStatuses(Arrays.asList(statuses));
        return job;
    }

    @Test
    public void failsWithTheLastStateOfTheJob() {
        assertTrue(CompletingTask.isLatestJobFailed(Collections.singletonList(job(1, JobState.ACTIVE, JobState.FAILED))));
        assertFalse(CompletingTask.isLatestJobFailed(Collections.singletonList(job(1, JobState.ACTIVE, JobState.COMPLETE))));
    }

    @Test
    public void ignoresAnEarlierSubmissionThatFailed() {
        assertFalse(CompletingTask.isLatestJobFailed(Arrays.asList(job(1, JobState.FAILED), job(10, JobState.COMPLETE))));
    }

    @Test
    public void acceptsProcessesWithoutJobs() {
        assertFalse(CompletingTask.isLatestJobFailed(Collections.emptyList()));
        assertFalse(CompletingTask.isLatestJobFailed(Collections.singletonList(job(1))));
    }
}
