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

import org.apache.airavata.common.utils.Mapper;
import org.apache.airavata.registry.core.entities.expcatalog.UserConfigurationDataEntity;
import org.apache.commons.lang3.ClassUtils;
import org.apache.thrift.TBase;
import org.apache.thrift.TFieldIdEnum;
import org.apache.thrift.meta_data.FieldMetaData;

import java.util.Arrays;
import java.util.List;
import java.util.Set;

/**
 * Maps between registry entities and Thrift models.
 */
public class ObjectMapperSingleton extends Mapper {

    private static ObjectMapperSingleton instance;

    private ObjectMapperSingleton(){}

    public static ObjectMapperSingleton getInstance(){
        if(instance == null) {
            instance = new ObjectMapperSingleton();
        }
        return instance;
    }

    @Override
    protected <T> T createBean(Class<T> beanClass) {
        T bean = super.createBean(beanClass);
        if (bean instanceof TBase) {
            setFieldsWithDefaults((TBase) bean);
        }
        return bean;
    }

    /**
     * Thrift sends a field only if it was set, and required fields fail validation otherwise. The mapper does not write
     * a value that the field already holds, so mark every field with a default value as set.
     * See AIRAVATA-3268 and AIRAVATA-3328.
     */
    private static <T extends TBase<T, F>, F extends TFieldIdEnum> void setFieldsWithDefaults(TBase<T, F> model) {
        for (F field : getFields(model)) {
            Object value = model.getFieldValue(field);
            if (value != null) {
                model.setFieldValue(field, value);
            }
        }
    }

    /** Skips primitive fields that were never set on the Thrift source. */
    @Override
    protected boolean isSkipped(Object source, String targetProperty, Object value) {
        return source instanceof TBase && value != null && ClassUtils.isPrimitiveOrWrapper(value.getClass())
                && isUnset((TBase) source, targetProperty);
    }

    private static <T extends TBase<T, F>, F extends TFieldIdEnum> boolean isUnset(TBase<T, F> model, String fieldName) {
        for (F field : getFields(model)) {
            if (field.getFieldName().equals(fieldName)) {
                return !model.isSet(field);
            }
        }
        return false;
    }

    private static <T extends TBase<T, F>, F extends TFieldIdEnum> Set<F> getFields(TBase<T, F> model) {
        return (Set<F>) FieldMetaData.getStructMetaDataMap((Class<T>) model.getClass()).keySet();
    }

    /** The scheduling columns belong to the user configuration entity itself. */
    @Override
    protected String getSelfProperty(Class<?> beanClass) {
        return beanClass == UserConfigurationDataEntity.class ? "computationalResourceScheduling" : null;
    }

    /** Entities store these lists as comma-separated text. */
    @Override
    protected Object convert(Object value, Class<?> targetType, String targetProperty) {
        if (targetProperty.equals("emailAddresses") || targetProperty.equals("rootCauseErrorIdList")) {
            if (value instanceof String && targetType == List.class) {
                return value.equals("") ? null : Arrays.asList(((String) value).split(","));
            } else if (value instanceof List && targetType == String.class) {
                return ((List<?>) value).isEmpty() ? null : String.join(",", (List<String>) value);
            }
        }
        return super.convert(value, targetType, targetProperty);
    }
}
