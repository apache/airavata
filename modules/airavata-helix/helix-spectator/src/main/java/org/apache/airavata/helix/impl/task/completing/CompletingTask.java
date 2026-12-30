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

import org.apache.airavata.common.utils.AiravataUtils;
import org.apache.airavata.helix.core.util.MonitoringUtil;
import org.apache.airavata.helix.impl.task.AiravataTask;
import org.apache.airavata.helix.impl.task.TaskContext;
import org.apache.airavata.helix.task.api.TaskHelper;
import org.apache.airavata.helix.task.api.annotation.TaskDef;
import org.apache.airavata.helix.task.api.annotation.TaskParam;
import org.apache.airavata.model.commons.ErrorModel;
import org.apache.airavata.model.job.JobModel;
import org.apache.airavata.model.status.JobState;
import org.apache.airavata.model.status.JobStatus;
import org.apache.airavata.model.status.ProcessState;
import org.apache.helix.task.TaskResult;
import org.apache.thrift.TException;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.util.Comparator;
import java.util.List;

@TaskDef(name = "Completing Task")
public class CompletingTask extends AiravataTask {

    private final static Logger logger = LoggerFactory.getLogger(CompletingTask.class);

    private static final String JOB_FAILED_MESSAGE = "The cluster reported that the job failed. It may have run out of "
            + "time or stopped with an error. The outputs written until then were copied.";

    @Override
    public TaskResult onRun(TaskHelper helper, TaskContext taskContext) {
        logger.info("Starting completing task for task " + getTaskId() + ", experiment id " + getExperimentId());
        if (hasFailedJob()) {
            logger.info("Job of process " + getProcessId() + " failed on the cluster");
            ErrorModel error = new ErrorModel();
            error.setUserFriendlyMessage(JOB_FAILED_MESSAGE);
            error.setActualErrorMessage(JOB_FAILED_MESSAGE);
            error.setCreationTime(AiravataUtils.getCurrentTimestamp().getTime());
            saveProcessError(error);
            saveExperimentError(error);
            saveAndPublishProcessStatus(ProcessState.FAILED);
            cleanup();
            return onSuccess("Outputs of the failed job of process " + getProcessId() + " are staged");
        }
        logger.info("Process " + getProcessId() + " successfully completed");
        saveAndPublishProcessStatus(ProcessState.COMPLETED);
        cleanup();
        return onSuccess("Process " + getProcessId() + " successfully completed");
    }

    private boolean hasFailedJob() {
        try {
            return isLatestJobFailed(getRegistryServiceClient().getJobs("processId", getProcessId()));
        } catch (TException e) {
            throw new IllegalStateException("Failed to fetch the jobs of process " + getProcessId(), e);
        }
    }

    /** A process has more than one job when its submission was retried. */
    static boolean isLatestJobFailed(List<JobModel> jobs) {
        return jobs.stream()
                .max(Comparator.comparingLong(JobModel::getCreationTime))
                .flatMap(job -> job.getJobStatuses().stream().max(Comparator.comparingLong(JobStatus::getTimeOfStateChange)))
                .filter(status -> status.getJobState() == JobState.FAILED)
                .isPresent();
    }

    @Override
    public void onCancel(TaskContext taskContext) {

    }
}
