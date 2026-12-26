/**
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
package org.apache.airavata.common.utils;

import org.apache.commons.lang3.ClassUtils;
import org.apache.commons.lang3.StringUtils;

import java.beans.IntrospectionException;
import java.beans.Introspector;
import java.beans.PropertyDescriptor;
import java.lang.reflect.Method;
import java.lang.reflect.ParameterizedType;
import java.lang.reflect.Type;
import java.math.BigInteger;
import java.sql.Timestamp;
import java.util.ArrayList;
import java.util.Collection;
import java.util.Collections;
import java.util.Date;
import java.util.HashMap;
import java.util.IdentityHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

/**
 * Copies a bean into a new bean of another class, such as a JPA entity into its Thrift model and back.
 * Properties match by name, exactly or else ignoring case. Nested beans, collections and maps are copied,
 * and simple values are converted to the type of the target property.
 */
public class Mapper {

    private final Map<List<Class<?>>, List<PropertyPair>> propertyPairs = new ConcurrentHashMap<>();

    public <T> T map(Object source, Class<T> targetClass) {
        if (source == null || targetClass == null) {
            throw new IllegalArgumentException("Source object and target class must not be null");
        }
        T target = createBean(targetClass);
        copyProperties(source, target, new IdentityHashMap<>());
        return target;
    }

    protected <T> T createBean(Class<T> beanClass) {
        try {
            return beanClass.getConstructor().newInstance();
        } catch (ReflectiveOperationException e) {
            throw new IllegalStateException("Cannot create " + beanClass.getName(), e);
        }
    }

    protected boolean isSkipped(Object source, String targetProperty, Object value) {
        return false;
    }

    /** Name of a property that stands for the bean itself, or null. */
    protected String getSelfProperty(Class<?> beanClass) {
        return null;
    }

    protected Object convert(Object value, Class<?> targetType, String targetProperty) {
        Class<?> type = ClassUtils.primitiveToWrapper(targetType);
        if (type.isInstance(value)) {
            return value;
        } else if (type == String.class) {
            return value.toString();
        } else if (value.equals("")) {
            return null;
        } else if (type.isEnum()) {
            return Enum.valueOf(type.asSubclass(Enum.class), value.toString());
        } else if (type == Long.class && value instanceof Date) {
            return ((Date) value).getTime();
        } else if (type == Long.class && value instanceof Number) {
            return ((Number) value).longValue();
        } else if (type == Timestamp.class && value instanceof Long) {
            return new Timestamp((Long) value);
        } else if (type == Date.class && value instanceof Long) {
            return new Date((Long) value);
        } else if (type == BigInteger.class && value instanceof Long) {
            return BigInteger.valueOf((Long) value);
        } else if (type == Short.class && value instanceof Boolean) {
            return (short) ((Boolean) value ? 1 : 0);
        } else if (type == Boolean.class && (value.equals((short) 0) || value.equals((short) 1))) {
            return value.equals((short) 1);
        }
        throw new IllegalArgumentException("Cannot convert " + value.getClass().getName() + " to " + type.getName());
    }

    private void copyProperties(Object source, Object target, Map<Object, List<Object>> copies) {
        copies.computeIfAbsent(source, key -> new ArrayList<>()).add(target);
        List<Class<?>> classes = List.of(source.getClass(), target.getClass());
        for (PropertyPair pair : propertyPairs.computeIfAbsent(classes, key -> pairProperties(key.get(0), key.get(1)))) {
            try {
                Object value = pair.source.read(source);
                if (!isSkipped(source, pair.target.name, value)) {
                    pair.target.write(target, value == null ? null : copy(value, target, pair.target, copies));
                }
            } catch (ReflectiveOperationException | RuntimeException e) {
                throw new IllegalStateException("Cannot map " + source.getClass().getName() + " to "
                        + target.getClass().getName() + "." + pair.target.name, e);
            }
        }
    }

    private Object copy(Object value, Object target, Property property, Map<Object, List<Object>> copies)
            throws ReflectiveOperationException {
        if (value instanceof Map && Map.class.isAssignableFrom(property.type)) {
            Map<Object, Object> existing = (Map<Object, Object>) property.read(target);
            Map<Object, Object> result = existing != null ? existing : new HashMap<>();
            // not putAll, which would size the table differently and so change the iteration order
            ((Map<?, ?>) value).forEach(result::put);
            return result;
        } else if (value instanceof Collection && Collection.class.isAssignableFrom(property.type)) {
            Collection<Object> existing = (Collection<Object>) property.read(target);
            Collection<Object> result = existing != null ? existing : new ArrayList<>();
            for (Object element : (Collection<?>) value) {
                result.add(element == null ? null
                        : copyElement(element, null, property.elementType, property.name, copies));
            }
            return result;
        } else if (value instanceof byte[] && property.type == byte[].class) {
            return ((byte[]) value).clone();
        }
        return copyElement(value, isSimple(property.type) ? null : property.read(target), property.type, property.name, copies);
    }

    private Object copyElement(Object value, Object existing, Class<?> targetType, String targetProperty,
                               Map<Object, List<Object>> copies) {
        if (isSimple(value.getClass()) || isSimple(targetType)) {
            return convert(value, targetType, targetProperty);
        }
        for (Object copy : copies.getOrDefault(value, Collections.emptyList())) {
            if (targetType.isInstance(copy)) {
                return copy;
            }
        }
        Object result = existing != null ? existing : createBean(targetType);
        copyProperties(value, result, copies);
        return result;
    }

    private static boolean isSimple(Class<?> type) {
        return ClassUtils.isPrimitiveOrWrapper(type) || type == String.class || type.isEnum()
                || Number.class.isAssignableFrom(type) || Date.class.isAssignableFrom(type);
    }

    private List<PropertyPair> pairProperties(Class<?> sourceClass, Class<?> targetClass) {
        List<Property> sourceProperties = getProperties(sourceClass);
        List<PropertyPair> pairs = new ArrayList<>();
        for (Property target : getProperties(targetClass)) {
            Property source = findProperty(sourceProperties, target.name);
            if (target.isWritable() && source != null && source.isReadable()) {
                pairs.add(new PropertyPair(source, target));
            }
        }
        return pairs;
    }

    private static Property findProperty(List<Property> properties, String name) {
        Property match = null;
        for (Property property : properties) {
            if (property.name.equals(name)) {
                return property;
            } else if (property.name.equalsIgnoreCase(name)) {
                match = property;
            }
        }
        return match;
    }

    private List<Property> getProperties(Class<?> beanClass) {
        List<Property> properties = new ArrayList<>();
        String selfProperty = getSelfProperty(beanClass);
        if (selfProperty != null) {
            properties.add(new Property(selfProperty, beanClass));
        }
        try {
            for (PropertyDescriptor descriptor : Introspector.getBeanInfo(beanClass, Object.class).getPropertyDescriptors()) {
                properties.add(new Property(beanClass, descriptor));
            }
        } catch (IntrospectionException e) {
            throw new IllegalStateException("Cannot inspect " + beanClass.getName(), e);
        }
        return properties;
    }

    private static class PropertyPair {
        private final Property source;
        private final Property target;

        private PropertyPair(Property source, Property target) {
            this.source = source;
            this.target = target;
        }
    }

    private static class Property {
        private final String name;
        private final Class<?> type;
        private final Class<?> elementType;
        private final boolean self;
        private final Method getter;
        private final Method setter;

        private Property(String name, Class<?> beanClass) {
            this.name = name;
            this.type = beanClass;
            this.elementType = null;
            this.self = true;
            this.getter = null;
            this.setter = null;
        }

        private Property(Class<?> beanClass, PropertyDescriptor descriptor) {
            this.name = descriptor.getName();
            this.self = false;
            this.getter = descriptor.getReadMethod();
            this.setter = descriptor.getWriteMethod() != null ? descriptor.getWriteMethod()
                    : findFluentSetter(beanClass, name);
            this.type = setter != null ? setter.getParameterTypes()[0] : descriptor.getPropertyType();
            this.elementType = setter != null ? findElementType(setter.getGenericParameterTypes()[0]) : null;
        }

        /** The Introspector finds only setters that return void. */
        private static Method findFluentSetter(Class<?> beanClass, String name) {
            for (Method method : beanClass.getMethods()) {
                if (method.getName().equals("set" + StringUtils.capitalize(name)) && method.getParameterCount() == 1) {
                    return method;
                }
            }
            return null;
        }

        private static Class<?> findElementType(Type type) {
            if (type instanceof ParameterizedType) {
                Type argument = ((ParameterizedType) type).getActualTypeArguments()[0];
                return argument instanceof Class ? (Class<?>) argument : null;
            }
            return null;
        }

        private boolean isReadable() {
            return self || getter != null;
        }

        private boolean isWritable() {
            return self || setter != null;
        }

        private Object read(Object bean) throws ReflectiveOperationException {
            return self ? bean : getter.invoke(bean);
        }

        /** An unchanged value is not written, so a Thrift field that already holds it does not become set. */
        private void write(Object bean, Object value) throws ReflectiveOperationException {
            if (self || (value == null && type.isPrimitive()) || (getter != null && read(bean) == value)) {
                return;
            }
            setter.invoke(bean, value);
        }
    }
}
