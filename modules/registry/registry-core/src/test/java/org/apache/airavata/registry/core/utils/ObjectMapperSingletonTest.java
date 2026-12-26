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
 *
 */

package org.apache.airavata.registry.core.utils;

import org.apache.airavata.model.commons.ErrorModel;
import org.apache.airavata.model.experiment.UserConfigurationDataModel;
import org.apache.airavata.model.process.ProcessModel;
import org.apache.airavata.model.scheduling.ComputationalResourceSchedulingModel;
import org.apache.airavata.registry.core.entities.expcatalog.ProcessEntity;
import org.apache.airavata.registry.core.entities.expcatalog.ProcessErrorEntity;
import org.apache.airavata.registry.core.entities.expcatalog.UserConfigurationDataEntity;
import org.apache.thrift.TFieldRequirementType;
import org.junit.Assert;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;

public class ObjectMapperSingletonTest {

    public static class TestUserConfigurationDataModel {
        private boolean airavataAutoSchedule;

        public boolean isAiravataAutoSchedule() {
            return airavataAutoSchedule;
        }

        public void setAiravataAutoSchedule(boolean airavataAutoSchedule) {
            this.airavataAutoSchedule = airavataAutoSchedule;
        }
    }

    @Test
    public void testCopyBooleanFieldsWithDefaultValue() {

        TestUserConfigurationDataModel testUserConfigurationDataModel = new TestUserConfigurationDataModel();
        testUserConfigurationDataModel.setAiravataAutoSchedule(false);

        // Make sure these fields have default values
        Assert.assertNotNull("airavataAutoSchedule has default value", new UserConfigurationDataModel().getFieldValue(UserConfigurationDataModel._Fields.AIRAVATA_AUTO_SCHEDULE));
        Assert.assertNotNull("overrideManualScheduledParams has default value", new UserConfigurationDataModel().getFieldValue(UserConfigurationDataModel._Fields.OVERRIDE_MANUAL_SCHEDULED_PARAMS));
        Assert.assertNotNull("shareExperimentPublicly has default value", new UserConfigurationDataModel().getFieldValue(UserConfigurationDataModel._Fields.SHARE_EXPERIMENT_PUBLICLY));
        UserConfigurationDataModel userConfigurationDataModel = ObjectMapperSingleton.getInstance()
                .map(testUserConfigurationDataModel, UserConfigurationDataModel.class);

        Assert.assertTrue(userConfigurationDataModel.isSetAiravataAutoSchedule());
        Assert.assertFalse(userConfigurationDataModel.isAiravataAutoSchedule());
        Assert.assertTrue(
                "even though overrideManualScheduledParams isn't a field on the source object, since it has a default value it should be set",
                userConfigurationDataModel.isSetOverrideManualScheduledParams());
        Assert.assertFalse(userConfigurationDataModel.isOverrideManualScheduledParams());
        Assert.assertTrue(
                "even though shareExperimentPublicly isn't a field on the source object, since it has a default value it should be set",
                userConfigurationDataModel.isSetShareExperimentPublicly());
        Assert.assertFalse(userConfigurationDataModel.isShareExperimentPublicly());
    }

    @Test
    public void testRequiredFieldWithDefault() {
        Assert.assertEquals(TFieldRequirementType.REQUIRED, UserConfigurationDataModel.metaDataMap.get(UserConfigurationDataModel._Fields.AIRAVATA_AUTO_SCHEDULE).requirementType);
        Assert.assertFalse(new UserConfigurationDataModel().isSetAiravataAutoSchedule());

        Assert.assertTrue(ObjectMapperSingleton.getInstance().createBean(UserConfigurationDataModel.class).isSetAiravataAutoSchedule());
    }

    @Test
    public void testOptionalFieldWithDefault() {
        Assert.assertEquals(TFieldRequirementType.OPTIONAL, UserConfigurationDataModel.metaDataMap.get(UserConfigurationDataModel._Fields.SHARE_EXPERIMENT_PUBLICLY).requirementType);
        Assert.assertFalse(new UserConfigurationDataModel().isSetShareExperimentPublicly());

        Assert.assertTrue(ObjectMapperSingleton.getInstance().createBean(UserConfigurationDataModel.class).isSetShareExperimentPublicly());
    }

    @Test
    public void testSchedulingIsStoredInUserConfiguration() {
        ComputationalResourceSchedulingModel scheduling = new ComputationalResourceSchedulingModel();
        scheduling.setResourceHostId("host");
        scheduling.setTotalCPUCount(4);
        UserConfigurationDataModel model = new UserConfigurationDataModel();
        model.setComputationalResourceScheduling(scheduling);

        UserConfigurationDataEntity entity = ObjectMapperSingleton.getInstance().map(model, UserConfigurationDataEntity.class);
        Assert.assertEquals("host", entity.getResourceHostId());
        Assert.assertEquals(4, entity.getTotalCPUCount());

        scheduling = ObjectMapperSingleton.getInstance().map(entity, UserConfigurationDataModel.class).getComputationalResourceScheduling();
        Assert.assertEquals("host", scheduling.getResourceHostId());
        Assert.assertEquals(4, scheduling.getTotalCPUCount());
    }

    @Test
    public void testEmailAddressesAreStoredAsText() {
        ProcessModel model = new ProcessModel();
        model.setEmailAddresses(Arrays.asList("a@example.com", "b@example.com"));
        ProcessEntity entity = ObjectMapperSingleton.getInstance().map(model, ProcessEntity.class);
        Assert.assertEquals("a@example.com,b@example.com", entity.getEmailAddresses());
        Assert.assertEquals(model.getEmailAddresses(), ObjectMapperSingleton.getInstance().map(entity, ProcessModel.class).getEmailAddresses());

        model.setEmailAddresses(Collections.emptyList());
        Assert.assertNull(ObjectMapperSingleton.getInstance().map(model, ProcessEntity.class).getEmailAddresses());
    }

    @Test
    public void testUnsetPrimitiveIsSkipped() {
        ProcessModel model = new ProcessModel();
        Assert.assertNull(ObjectMapperSingleton.getInstance().map(model, ProcessEntity.class).getCreationTime());

        model.setCreationTime(0);
        Assert.assertEquals(0, ObjectMapperSingleton.getInstance().map(model, ProcessEntity.class).getCreationTime().getTime());
    }

    @Test
    public void testRootCauseErrorIdsAreStoredAsText() {
        ErrorModel model = new ErrorModel();
        model.setRootCauseErrorIdList(Arrays.asList("error1", "error2"));
        ProcessErrorEntity entity = ObjectMapperSingleton.getInstance().map(model, ProcessErrorEntity.class);
        Assert.assertEquals("error1,error2", entity.getRootCauseErrorIdList());
        Assert.assertEquals(model.getRootCauseErrorIdList(), ObjectMapperSingleton.getInstance().map(entity, ErrorModel.class).getRootCauseErrorIdList());
    }
}
